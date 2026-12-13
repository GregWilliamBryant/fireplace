package policy

import "testing"

func TestWorldWritableAndDisks(t *testing.T) {
	root, _ := repository(t)
	p := engine(t, root)
	shared(t, p, []string{
		"chmod -R 777 .", "chmod --recursive 0777 sub", "chmod -R a+rwx sub", "echo x > /dev/sda",
		"cat image >> /dev/nvme0n1", "cat image | tee /dev/disk2", "echo x >| /dev/mmcblk0p1",
	}, []string{
		"chmod -R 755 sub", "chmod 777 one.sh", "chmod -R u+w sub", "echo x > /dev/null", "echo x | tee /dev/stderr",
	})
}

func TestShellReadingAHereDocument(t *testing.T) {
	root, _ := repository(t)
	p := engine(t, root)
	checkedOut(t, root, "feature")
	shared(t, p, []string{
		"bash <<EOF\nrm -rf /\nEOF", "sh <<'EOF'\ngit push origin main\nEOF", "bash -s <<-EOF\n\tsudo ls\n\tEOF",
		"bash <<< 'git reset --hard'", "env bash <<EOF\nrm -rf ~\nEOF", "bash <<EOF\necho $(sudo ls)\nEOF",
		"bash <<A\nbash <<B\ncat ~/.netrc\nB\nA", "bash <<'EOF'\ns\\udo ls\nEOF",
	}, []string{
		// Backslashes reach the inner shell, so these stay quoted there.
		"bash <<'EOF'\necho it\\'s done\nEOF", "bash <<\"EOF\"\necho a\\;sudo\nEOF",
		"bash <<\\EOF\nprintf \"say \\\"hi\\\"\"\nEOF", "bash <<EOF\necho don\\'t\nEOF",
		"cat <<EOF > notes\nrm -rf /\nEOF", "bash <<EOF\necho done\nEOF", "bash check.sh <<EOF\nrm -rf /\nEOF",
		"python3 <<EOF\nprint('sudo')\nEOF", "bash <<EOF\ncd $DIR && make\nEOF",
	})
}

func TestCloudAndContainerCommands(t *testing.T) {
	root, _ := repository(t)
	p := engine(t, root)
	shared(t, p, []string{
		"aws s3 rb s3://b --force", "aws --profile prod s3 rb s3://b", "aws cloudformation delete-stack --stack-name x",
		"aws iam delete-user --user-name x", "aws --region eu-west-1 configure get aws_secret_access_key",
		"cdk destroy", "cdk --app x destroy Stack", "kubectl delete namespace kube-system",
		"kubectl --context prod delete ns kube-system", "kubectl delete all --all -A",
		"kubectl delete ns/kube-system", "docker volume prune -f", "podman volume prune",
		"docker run --privileged alpine", "docker container run --rm -v /:/host alpine", "docker run -itv /:/h alpine",
		"docker run --mount type=bind,source=/,target=/h alpine", "podman create --volume=/:/h alpine",
		"docker system prune -a --volumes -f", "docker --context x system prune --volumes",
	}, []string{
		"aws s3 ls", "aws s3 cp a s3://b/a", "aws cloudformation describe-stacks", "aws iam list-users",
		"aws configure list", "cdk diff", "kubectl delete pod web-1", "kubectl delete namespace staging",
		"kubectl delete all --all -n staging", "docker run --rm -v /tmp/data:/data alpine", "docker system prune -f",
		"docker volume ls", "docker image prune", "kubectl delete pod/web-1",
		"docker build -t x .", "docker run --privileged=false alpine",
	})
}
