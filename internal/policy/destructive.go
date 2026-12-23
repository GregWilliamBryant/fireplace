package policy

// Baseline checks for tools that can destroy more than the working directory.

import (
	"regexp"
	"slices"
	"strings"
)

// diskDevice matches a whole disk or one of its partitions.
var diskDevice = regexp.MustCompile(`^/dev/(sd[a-z]|hd[a-z]|vd[a-z]|xvd[a-z]|nvme[0-9]|mmcblk[0-9]|r?disk[0-9])`)

// cloudValued are each tool's options that take a separate value, which must not
// be read as part of the command.
var cloudValued = map[string]string{
	"aws":     "--profile --region --output --endpoint-url --query --color --ca-bundle --cli-read-timeout --cli-connect-timeout",
	"cdk":     "-a --app -c --context -o --output --profile",
	"kubectl": "-n --namespace --context --cluster --user --kubeconfig -s --server --token -l --selector --grace-period",
}

// disk denies writing straight to a disk.
func (s *shell) disk(w word) {
	if diskDevice.MatchString(w.text) {
		s.forbid(RuleDiskOverwrite, "writing to %s would overwrite a disk", w.text)
	}
}

func (s *shell) forbiddenChmod(args []word) {
	operands := operandsOf(args, "")
	if hasFlag(args, 'R', "--recursive") && len(operands) > 0 &&
		slices.Contains([]string{"777", "0777", "a+rwx", "ugo+rwx"}, operands[0].text) {
		s.forbid(RuleChmodOpen, "chmod -R %s lets anyone change every file below; set only the permissions needed", operands[0].text)
	}
}

// forbiddenCloud applies the DeniedCommands of a tool whose options may come
// between the words of the command.
func (s *shell) forbiddenCloud(name string, args []word) {
	operands := operandsOf(args, cloudValued[name])
	said := make([]string, len(operands))
	for i, w := range operands {
		said[i] = w.text
	}
	if name == "kubectl" && len(said) > 1 && said[0] == "delete" {
		// "delete ns/x" is "delete ns x".
		if kind, object, joined := strings.Cut(said[1], "/"); joined {
			said = slices.Concat([]string{said[0], kind, object}, said[2:])
		}
		if said[1] == "ns" || said[1] == "namespaces" {
			said[1] = "namespace"
		}
		if said[1] == "all" && hasFlag(args, 0, "--all") && hasFlag(args, 'A', "--all-namespaces") {
			s.forbid(RuleClusterDeleteAll, "this deletes everything in every namespace")
		}
	}
	for _, words := range DeniedCommands {
		if words[0] == name && startsWith(said, words[1:]) {
			s.forbid(RuleSharedResourceDestroy, "%s destroys shared resources or discloses keys; ask a person to run it", strings.Join(words, " "))
		}
	}
}

// startsWith reports whether said begins with words, as DeniedCommands means them.
func startsWith(said, words []string) bool {
	if len(said) < len(words) {
		return false
	}
	for i, w := range words {
		if prefix, ok := strings.CutSuffix(w, "*"); ok && strings.HasPrefix(said[i], prefix) {
			continue
		}
		if said[i] != w {
			return false
		}
	}
	return true
}

// forbiddenDocker denies containers that can take over the host, and pruning
// that deletes data volumes.
func (s *shell) forbiddenDocker(name string, args []word) {
	i := 0
	for i < len(args) && strings.HasPrefix(args[i].text, "-") {
		if slices.Contains([]string{"-H", "--host", "--context", "-c", "-l", "--log-level", "--config"}, args[i].text) {
			i++
		}
		i++
	}
	args = args[min(i, len(args)):]
	if len(args) > 0 && args[0].text == "container" {
		args = args[1:]
	}
	if len(args) == 0 {
		return
	}
	switch args[0].text {
	case "volume":
		if len(args) > 1 && args[1].text == "prune" {
			s.forbid(RuleContainerVolumePrune, "%s volume prune deletes data volumes", name)
		}
	case "system":
		if len(args) > 1 && args[1].text == "prune" && hasFlag(args, 0, "--volumes") {
			s.forbid(RuleContainerVolumePrune, "%s system prune --volumes deletes data volumes", name)
		}
	case "run", "create":
		for i, a := range args {
			if a.text == "--privileged" || a.text == "--privileged=true" {
				s.forbid(RuleContainerPrivileged, "a privileged container has full control of this machine")
			}
			next := args[i:min(i+2, len(args))]
			volume, ok := optionValue(next, "-v", "--volume")
			// -v at the end of a cluster, as in "-itv /:/host".
			if !ok && len(a.text) > 2 && a.text[0] == '-' && a.text[1] != '-' && a.text[len(a.text)-1] == 'v' && len(next) > 1 {
				volume = next[1]
			}
			mount, _ := optionValue(next, "--mount")
			fields := strings.Split(mount.text, ",")
			if strings.HasPrefix(volume.text, "/:") || slices.Contains(fields, "source=/") || slices.Contains(fields, "src=/") {
				s.forbid(RuleContainerRootMount, "mounting the file system root gives a container every file on this machine")
			}
		}
	}
}
