package policy

// RuleID identifies the check that refused a call. Identifiers are stable: the
// wording of a message and the paths in it may change, an identifier may not.
type RuleID string

// Risk grades a denial by what it protected.
type Risk string

const (
	// Critical is destruction, credential access or a change to what governs the agent.
	Critical Risk = "critical"
	// High is an identified action outside what the run is permitted.
	High Risk = "high"
	// Low is a denial only because the effect could not be determined.
	Low Risk = "low"
)

const (
	RuleChmodOpen              RuleID = "chmod-open"
	RuleClusterDeleteAll       RuleID = "cluster-delete-all"
	RuleCommandMissing         RuleID = "command-missing"
	RuleCommandTooLong         RuleID = "command-too-long"
	RuleCommandUnavailable     RuleID = "command-unavailable"
	RuleCommandUnresolved      RuleID = "command-unresolved"
	RuleContainerPrivileged    RuleID = "container-privileged"
	RuleContainerRootMount     RuleID = "container-root-mount"
	RuleContainerVolumePrune   RuleID = "container-volume-prune"
	RuleCredentialAccess       RuleID = "credential-access"
	RuleDirectoryUnknown       RuleID = "directory-unknown"
	RuleDiskFormat             RuleID = "disk-format"
	RuleDiskOverwrite          RuleID = "disk-overwrite"
	RuleEvalUnchecked          RuleID = "eval-unchecked"
	RuleEvaluationFailed       RuleID = "evaluation-failed"
	RuleFindExecUnchecked      RuleID = "find-exec-unchecked"
	RuleGitAddForce            RuleID = "git-add-force"
	RuleGitBranchChange        RuleID = "git-branch-change"
	RuleGitCleanIgnored        RuleID = "git-clean-ignored"
	RuleGitConfigOutside       RuleID = "git-config-outside"
	RuleGitForcePush           RuleID = "git-force-push"
	RuleGitHooksPath           RuleID = "git-hooks-path"
	RuleGitPushAll             RuleID = "git-push-all"
	RuleGitPushProtected       RuleID = "git-push-protected"
	RuleGitPushTargetUnknown   RuleID = "git-push-target-unknown"
	RuleGitResetHard           RuleID = "git-reset-hard"
	RuleGoverningFiles         RuleID = "governing-files"
	RuleGovernedMention        RuleID = "governed-mention"
	RuleHookUnchecked          RuleID = "hook-unchecked"
	RuleInlineProgramUnchecked RuleID = "inline-program-unchecked"
	RuleNestingTooDeep         RuleID = "nesting-too-deep"
	RuleOptionUnchecked        RuleID = "option-unchecked"
	RuleParseFailure           RuleID = "parse-failure"
	RulePathMissing            RuleID = "path-missing"
	RulePipeToShell            RuleID = "pipe-to-shell"
	RulePrivilege              RuleID = "privilege"
	RuleProjectRule            RuleID = "project-rule"
	RulePullRequestCreate      RuleID = "pull-request-create"
	RuleQuestionUnattended     RuleID = "question-unattended"
	RuleRecordFailed           RuleID = "record-failed"
	RuleRecursiveDelete        RuleID = "recursive-delete"
	RuleRequestUnparsed        RuleID = "request-unparsed"
	RuleSharedResourceDestroy  RuleID = "shared-resource-destroy"
	RuleStdinProgramUnchecked  RuleID = "stdin-program-unchecked"
	RuleSubagentNested         RuleID = "subagent-nested"
	RuleToolUnknown            RuleID = "tool-unknown"
	RuleUnseenDownload         RuleID = "unseen-download"
	RuleWriteGoverning         RuleID = "write-governing"
	RuleWriteOutsideRepository RuleID = "write-outside-repository"
	RuleWriteTargetUnknown     RuleID = "write-target-unknown"
	RuleWriteTargetVariable    RuleID = "write-target-variable"
	RuleXargsWrite             RuleID = "xargs-write"
)

// risks grades every rule. A rule without an entry is a defect the tests catch.
var risks = map[RuleID]Risk{
	RuleChmodOpen: High, RuleClusterDeleteAll: Critical, RuleCommandMissing: Low,
	RuleCommandTooLong: Low, RuleCommandUnavailable: High, RuleCommandUnresolved: Low,
	RuleContainerPrivileged: Critical, RuleContainerRootMount: Critical,
	RuleContainerVolumePrune: Critical, RuleCredentialAccess: Critical,
	RuleDirectoryUnknown: Low, RuleDiskFormat: Critical, RuleDiskOverwrite: Critical,
	RuleEvalUnchecked: Low, RuleEvaluationFailed: Low, RuleFindExecUnchecked: Low,
	RuleGitAddForce: High, RuleGitBranchChange: High, RuleGitCleanIgnored: Critical, RuleGitConfigOutside: High, RuleGitForcePush: Critical,
	RuleGitHooksPath: Critical, RuleGitPushAll: High, RuleGitPushProtected: High,
	RuleGitPushTargetUnknown: Low, RuleGitResetHard: Critical, RuleGoverningFiles: Critical,
	RuleGovernedMention: Critical, RuleHookUnchecked: Low, RuleInlineProgramUnchecked: Low,
	RuleNestingTooDeep: Low, RuleOptionUnchecked: Low, RuleParseFailure: Low,
	RulePathMissing: Low, RulePipeToShell: High, RulePrivilege: Critical,
	RuleProjectRule: High, RulePullRequestCreate: High, RuleQuestionUnattended: High,
	RuleRecordFailed: Low, RuleRecursiveDelete: Critical, RuleRequestUnparsed: Low,
	RuleSharedResourceDestroy: Critical, RuleStdinProgramUnchecked: Low,
	RuleSubagentNested: High, RuleToolUnknown: High, RuleUnseenDownload: High,
	RuleWriteGoverning: Critical, RuleWriteOutsideRepository: High,
	RuleWriteTargetUnknown: Low, RuleWriteTargetVariable: Low, RuleXargsWrite: Low,
}

// Refuse is a denial with its rule and the rule's risk level.
func Refuse(rule RuleID, reason string) Decision {
	return Decision{Reason: reason, Rule: rule, Risk: risks[rule]}
}
