//go:build !linux

package worker

func procTargetsBusy(_ []activeExecSnapshot, _ []string) (string, bool) {
	return "", false
}
