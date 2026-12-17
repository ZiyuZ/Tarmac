package cli

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/python"
)

func TestPythonVendor(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "src", "my package")
	path := filepath.Join(dir, "tarmac.py")
	rejected := func(args ...string) {
		t.Helper()
		if err := cmdPython(append([]string{"vendor"}, args...), io.Discard); err == nil {
			t.Fatalf("unexpected success: %q", args)
		}
	}
	check := func(want string) {
		t.Helper()
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("unexpected module at %s: %v", path, err)
		}
	}
	rejected()
	rejected("--update", dir)
	if got := strings.TrimSpace(runCLI(t, "python", "vendor", dir)); got != path {
		t.Fatal(got)
	}
	source := runCLI(t, "python")
	if source != python.Module {
		t.Fatal("source differs from embedded SDK")
	}
	check(vendorSource(source))
	runCLI(t, "python", "vendor", dir)
	for _, src := range []string{"# local project code", vendorSource(source) + "# local edit\n"} {
		if err := os.WriteFile(path, []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
		rejected(dir)
		rejected("--update", dir)
		check(src)
	}
	previous := strings.ReplaceAll(vendorSource("def previous():\n    pass\n"), "\n", "\r\n")
	if err := os.WriteFile(path, []byte(previous), 0600); err != nil {
		t.Fatal(err)
	}
	rejected(dir)
	check(previous)
	runCLI(t, "python", "vendor", "--update", dir)
	check(vendorSource(source))
	if err := os.Rename(path, path+".bak"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path+".bak", path); err != nil {
		t.Skip(err)
	}
	rejected(dir, "--update")
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("replaced a symlink")
	}
}

func TestPythonHelpMatchesVendoredInterface(t *testing.T) {
	help := runCLI(t, "python", "--help")
	if help != runCLI(t, "help", "python") || !strings.Contains(help, "tarmac python vendor") || !strings.Contains(help, "--inject-python") {
		t.Fatal(help)
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip(err)
	}
	project := t.TempDir()
	runCLI(t, "python", "vendor", project)
	// Check that the bundled help stays accurate as the Python SDK evolves.
	cmd := exec.Command(py, "-S", "-c", `
import inspect, sys
from pathlib import Path
import tarmac
from tarmac import Job, LogHandler, Resources, Runtime, job, resources, runtime
assert Path(tarmac.__file__).resolve() == Path("tarmac.py").resolve()
assert isinstance(job, Job)
assert isinstance(resources, Resources)
assert isinstance(runtime, Runtime)
assert set(tarmac.__all__) == {"Job", "LogHandler", "Resources", "Runtime", "__version__", "job", "resources", "runtime"}
assert not hasattr(tarmac, "metrics") and not hasattr(tarmac, "progress")
assert not hasattr(job, "resource") and not hasattr(job, "resources_dir") and not hasattr(job, "project_resources_dir")
help_text = sys.stdin.read().replace('"', "'")
for prefix, obj, attrs in (
    ("runtime", runtime, ("enabled", "node_id", "project", "gpus", "tmp_dir")),
    ("resources", resources, ("project_dir", "shared_dir")),
    ("job", job, ("job_id", "job_name", "batch_id", "execution_id", "attempt", "output_dir", "artifacts_dir")),
):
    for name in attrs:
        assert hasattr(obj, name) and f"{prefix}.{name}" in help_text, (prefix, name)
for prefix, obj in (("job", job), ("resources", resources), ("runtime", runtime)):
    for name in dir(obj):
        if name.startswith("_"):
            continue
        fn = getattr(obj, name)
        if not callable(fn):
            continue
        signature = inspect.signature(fn)
        params = [p.replace(annotation=inspect.Parameter.empty) for p in signature.parameters.values()]
        signature = signature.replace(parameters=params, return_annotation=inspect.Signature.empty)
        assert f"{prefix}.{name}{signature}" in help_text, (prefix, name, signature)
handler_sig = inspect.signature(LogHandler)
handler_params = [p.replace(annotation=inspect.Parameter.empty) for p in handler_sig.parameters.values()]
handler_sig = handler_sig.replace(parameters=handler_params, return_annotation=inspect.Signature.empty)
assert f"LogHandler{handler_sig}" in help_text, handler_sig
`)
	cmd.Dir = project
	cmd.Stdin = strings.NewReader(help)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
}

func TestPythonInjectionSubmittedAndExported(t *testing.T) {
	addr := startCLIEnv(t)
	dir := t.TempDir()
	runCLI(t, "run", "-a", addr, "--batch", "py", "--name", "one", "--node", "absent", "--work-dir", dir, "--inject-python", "--", "true")
	runCLI(t, "run", "-a", addr, "--batch", "py", "--name", "two", "--node", "absent", "--work-dir", dir, "--", "true")
	doc, err := parseBatchSubmitDoc([]byte(runCLI(t, "export", "-a", addr, "py")))
	if err != nil || len(doc.Jobs) != 2 {
		t.Fatal(doc, err)
	}
	for _, j := range doc.Jobs {
		if (j.InjectPython != nil && *j.InjectPython) != (j.Name == "one") {
			t.Errorf("incorrect opt-in for %s: %v", j.Name, j.InjectPython)
		}
	}
}
