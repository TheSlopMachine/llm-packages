package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const testBase = "https://github.com/example/tool/releases/download/v1.2/"

func TestParseChecksums(t *testing.T) {
	text := strings.Join([]string{
		strings.Repeat("a", 64) + "  linux_amd64/tool_linux_amd64.zip",
		strings.Repeat("b", 64) + "  windows_386/tool_windows_386.zip",
		strings.Repeat("c", 64) + "  other_linux_amd64.zip",
		strings.Repeat("d", 64) + "  notes.txt",
		"",
	}, "\n")
	assets, err := parseChecksums(text, "tool", testBase)
	if err != nil {
		t.Fatal(err)
	}
	if len(assets) != 2 {
		t.Fatalf("got %d assets, want 2: %v", len(assets), assets)
	}
	want := Asset{URL: testBase + "tool_linux_amd64.zip", SHA256: strings.Repeat("a", 64)}
	if assets["linux_amd64"] != want {
		t.Fatalf("linux_amd64 = %+v, want %+v", assets["linux_amd64"], want)
	}
}

func TestParseChecksumsRejects(t *testing.T) {
	cases := map[string]string{
		"malformed": "zz  tool_linux_amd64.zip",
		"duplicate": strings.Repeat("a", 64) + "  a/tool_linux_amd64.zip\n" + strings.Repeat("b", 64) + "  b/tool_linux_amd64.zip",
		"empty":     strings.Repeat("a", 64) + "  notes.txt",
	}
	for name, text := range cases {
		if _, err := parseChecksums(text, "tool", testBase); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestVersionFromTag(t *testing.T) {
	for tag, want := range map[string]string{"v0.12": "0.12", "v1.2.3": "1.2.3", "2.0": "2.0"} {
		got, err := versionFromTag(tag)
		if err != nil || got != want {
			t.Errorf("versionFromTag(%q) = %q, %v; want %q", tag, got, err, want)
		}
	}
	for _, tag := range []string{"v1.0.0-beta", "latest", "v"} {
		if _, err := versionFromTag(tag); err == nil {
			t.Errorf("versionFromTag(%q): expected an error", tag)
		}
	}
}

func testRelease(platforms ...string) Release {
	release := Release{
		App:     App{Name: "llm-tool", Binary: "llm-tool", Description: `Tool "#1"`, Homepage: "https://example.com", License: "MIT"},
		Version: "1.2",
		Tag:     "v1.2",
		Assets:  map[string]Asset{},
	}
	for _, platform := range platforms {
		release.Assets[platform] = Asset{URL: testBase + platform + ".zip", SHA256: platform}
	}
	return release
}

func TestRenderFormula(t *testing.T) {
	formula, err := renderFormula(testRelease("darwin_arm64", "linux_amd64", "linux_arm"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(formula)
	for _, want := range []string{
		"class LlmTool < Formula",
		`desc "Tool \"\#1\""`,
		"on_macos do\n    on_arm do\n      url \"" + testBase + "darwin_arm64.zip\"",
		"on_linux do\n    on_intel do",
		`bin.install "llm-tool"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("formula misses %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "on_macos do\n    on_intel") || strings.Contains(text, "linux_arm.zip") {
		t.Errorf("formula holds an archive it must skip:\n%s", text)
	}

	none, err := renderFormula(testRelease("windows_amd64"))
	if err != nil || none != nil {
		t.Errorf("Windows-only release: formula = %q, err = %v; want nil", none, err)
	}
}

func TestRenderScoop(t *testing.T) {
	manifest, err := renderScoop(testRelease("windows_amd64", "windows_arm64", "linux_amd64"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(manifest)
	for _, want := range []string{`"64bit"`, `"arm64"`, `"extract_to": "bin"`, `"bin": "bin\\llm-tool.exe"`, `$dir\\share\\llm-tool\\package-manager\" -Value Scoop`} {
		if !strings.Contains(text, want) {
			t.Errorf("manifest misses %s:\n%s", want, text)
		}
	}
	if strings.Contains(text, `"32bit"`) {
		t.Errorf("manifest holds a missing architecture:\n%s", text)
	}

	none, err := renderScoop(testRelease("linux_amd64"))
	if err != nil || none != nil {
		t.Errorf("Linux-only release: manifest = %q, err = %v; want nil", none, err)
	}
}

func testService() *Service {
	return newService("llm-tool")
}

func TestNewServiceFollowsLifecycle(t *testing.T) {
	service := newService("llm-tool")
	if strings.Join(service.Arguments, " ") != "serve --launched-by daemon" || service.ConfigurationFile != ".env" || service.EnvironmentPrefix != "LLM_TOOL_" {
		t.Errorf("service = %+v", service)
	}
}

func TestLoadAppsFillsService(t *testing.T) {
	path := filepath.Join(t.TempDir(), "apps.json")
	write := func(service string) {
		content := `{"apps":[{"name":"llm-tool","repository":"a/b","binary":"llm-tool","description":"d","homepage":"h","license":"MIT","service":` + service + `}]}`
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{}`)
	apps, err := loadApps(path)
	if err != nil || apps[0].Service == nil || apps[0].Service.EnvironmentPrefix != "LLM_TOOL_" {
		t.Fatalf("loadApps = %+v, %v", apps, err)
	}
	for _, service := range []string{`{"arguments":["serve"]}`, `{"configuration":{"A":"b"}}`} {
		write(service)
		if _, err := loadApps(path); err == nil {
			t.Errorf("loadApps accepted service %s", service)
		}
	}
}

func TestRenderFormulaService(t *testing.T) {
	release := testRelease("linux_amd64")
	release.Service = testService()
	formula, err := renderFormula(release)
	if err != nil {
		t.Fatal(err)
	}
	text := string(formula)
	for _, want := range []string{
		`(prefix/"share/llm-tool/package-manager").write "Homebrew\n"`,
		`run [opt_bin/"llm-tool", "serve"]`,
		`log_path var/"log/llm-tool.log"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("formula misses %q:\n%s", want, text)
		}
	}
}

func TestRenderService(t *testing.T) {
	release := testRelease("linux_amd64")
	release.Description = "Tool 100%"
	release.Service = testService()
	files := map[string][]byte{}
	if err := renderService(release, files); err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"linux/configuration":            {"# Package configuration. The service and `sudo llm-tool` read this file.\n"},
		"freebsd/configuration":          {"`sudo llm-tool config list` shows every setting and its default.\n"},
		"linux/llm-tool.service":         {"Description=Tool 100%%\n", "Wants=network-online.target llm-tool-updater.service\n", "ExecStart=/usr/bin/llm-tool serve --launched-by daemon\n", "User=llm-tool\n", "ExecStopPost=+/bin/sh -c 'if [ -r /run/llm-tool-update/updating ]", `exec systemctl --no-block stop llm-tool-updater.service'`},
		"linux/llm-tool-updater.service": {"Environment=LLM_TOOL_CONFIGURATION_FILE=/etc/llm-tool/.env\n", "ExecStart=/usr/bin/llm-tool update-agent\n", "Restart=always\n", "StartLimitIntervalSec=0\n"},
		"linux/postinstall.sh":           {"useradd --system --gid llm-tool --home-dir /var/lib/llm-tool", "chown llm-tool:llm-tool /etc/llm-tool /var/lib/llm-tool /var/cache/llm-tool /etc/llm-tool/.env\n", "systemctl try-restart llm-tool.service"},
		"linux/preremove.sh":             {"systemctl disable --now llm-tool.service\n", "systemctl stop llm-tool-updater.service\n"},
		"linux/postremove.sh":            {"systemctl daemon-reload"},
		"alpine/llm-tool.initd":          {"command=/usr/bin/llm-tool\n", "command_args='serve --launched-by daemon'\n", "export HOME=/var/lib/llm-tool\n", "output_log=/var/log/llm-tool/llm-tool.log\n", "want llm-tool-updater\n", "[ -r '/run/llm-tool-update/updating' ]", "rc-service --ifstarted llm-tool-updater stop\n"},
		"alpine/llm-tool-updater.initd":  {"command=/usr/bin/llm-tool\n", "command_args='update-agent'\n", "respawn_max=0\n", "output_log=/var/log/llm-tool-updater.log\n", "export 'LLM_TOOL_CONFIGURATION_FILE=/etc/llm-tool/.env'\n"},
		"alpine/preinstall.sh":           {"adduser -S -D -H -h /var/lib/llm-tool"},
		"alpine/postinstall.sh":          {"chown llm-tool:llm-tool /var/lib/llm-tool /var/cache/llm-tool /etc/llm-tool/.env\n"},
		"alpine/postupgrade.sh":          {"rc-service --ifstarted llm-tool restart"},
		"alpine/preremove.sh":            {"rc-service --ifstarted llm-tool stop\n", "rc-service --ifstarted llm-tool-updater stop\n"},
		"freebsd/llm_tool":               {"name=llm_tool\n", "# REQUIRE: LOGIN NETWORKING llm_tool_updater\n", `llm_tool_env="HOME=/var/db/llm-tool"`, "-T llm-tool /usr/local/bin/llm-tool serve --launched-by daemon\"", "service llm_tool_updater onestatus >/dev/null 2>&1 || service llm_tool_updater onestart\n", "[ -r '/var/run/llm-tool-update/updating' ]", "service llm_tool_updater onestop\n"},
		"freebsd/llm_tool_updater":       {"name=llm_tool_updater\n", ": ${llm_tool_updater_enable:=${llm_tool_enable:-NO}}\n", "llm_tool_updater_env='LLM_TOOL_CONFIGURATION_FILE=/usr/local/etc/llm-tool/.env'\n", "pidfile=/var/run/llm-tool-updater.pid\n", "-T llm-tool-updater /usr/local/bin/llm-tool update-agent\""},
		"freebsd/post-install.sh":        {"\nset -e\n", "pw useradd llm-tool -g llm-tool -d /var/db/llm-tool", "pkill -TERM -P \"$(cat /var/run/llm-tool/llm-tool.pid)\" || [ $? -eq 1 ]"},
		"freebsd/pre-deinstall.sh":       {"if [ -n \"${PKG_UPGRADE:-}\" ]; then\n\texit 0\n", "for service in llm_tool llm_tool_updater; do\n"},
	}
	if len(files) != len(want) {
		t.Errorf("rendered %d files, want %d: %v", len(files), len(want), keys(files))
	}
	for file, fragments := range want {
		content, ok := files[filepath.Join("services", "llm-tool", filepath.FromSlash(file))]
		if !ok {
			t.Errorf("missing %s", file)
			continue
		}
		for _, fragment := range fragments {
			if !strings.Contains(string(content), fragment) {
				t.Errorf("%s misses %q:\n%s", file, fragment, content)
			}
		}
	}
	if content := string(files[filepath.Join("services", "llm-tool", "alpine", "postinstall.sh")]); strings.Contains(content, "rc-service") {
		t.Errorf("postinstall restarts the service:\n%s", content)
	}
	if content := string(files[filepath.Join("services", "llm-tool", "freebsd", "post-install.sh")]); strings.Contains(content, "onerestart") {
		t.Errorf("pkg kills a service that its script starts:\n%s", content)
	}
	// An upgrade starts a stopped agent. A restart would kill the upgrade the agent runs.
	starts := map[string]string{
		"linux/postinstall.sh":    "\t\tsystemctl start llm-tool-updater.service\n",
		"alpine/postupgrade.sh":   "\t\trc-service --ifstopped llm-tool-updater start\n",
		"freebsd/post-install.sh": "echo \"/usr/sbin/service llm_tool_updater onestart\" | at now",
	}
	for script, start := range starts {
		content := string(files[filepath.Join("services", "llm-tool", filepath.FromSlash(script))])
		if !strings.Contains(content, start) {
			t.Errorf("%s misses %q:\n%s", script, start, content)
		}
		for _, line := range strings.Split(content, "\n") {
			if strings.Contains(line, "updater") && strings.Contains(line, "restart") {
				t.Errorf("%s restarts the update agent: %s", script, line)
			}
		}
	}
	if content := string(files[filepath.Join("services", "llm-tool", "alpine", "postinstall.sh")]); strings.Contains(content, "updater") {
		t.Errorf("a fresh install starts the update agent:\n%s", content)
	}

	none := map[string][]byte{}
	if err := renderService(testRelease("linux_amd64"), none); err != nil || len(none) != 0 {
		t.Errorf("release without service: files = %v, err = %v; want none", keys(none), err)
	}

	// Propagating stop from the main unit via systemd directives kills the
	// update agent mid-update whenever it stops the main unit.
	updaterUnit := string(files[filepath.Join("services", "llm-tool", "linux", "llm-tool-updater.service")])
	for _, forbidden := range []string{"\nPartOf=", "\nBindsTo=", "\nStopWhenUnneeded="} {
		if strings.Contains(updaterUnit, forbidden) {
			t.Errorf("llm-tool-updater.service contains %q:\n%s", strings.TrimSpace(forbidden), updaterUnit)
		}
	}
	for file, marker := range map[string]string{
		"linux/llm-tool.service": "/run/llm-tool-update/updating",
		"alpine/llm-tool.initd":  "/run/llm-tool-update/updating",
		"freebsd/llm_tool":       "/var/run/llm-tool-update/updating",
	} {
		content := string(files[filepath.Join("services", "llm-tool", filepath.FromSlash(file))])
		for _, required := range []string{marker, "kill -0", "0*|*[!0-9]*)"} {
			if !strings.Contains(content, required) {
				t.Errorf("%s misses %q:\n%s", file, required, content)
			}
		}
	}
}

func TestStopHooksPreserveActiveUpdater(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not available")
	}
	release := testRelease("linux_amd64")
	release.Service = testService()
	files := map[string][]byte{}
	if err := renderService(release, files); err != nil {
		t.Fatal(err)
	}

	// Extract the shell snippet after "ExecStopPost=+/bin/sh -c '" and unescape
	// systemd's "$$" so we execute the exact script systemd passes to /bin/sh.
	unit := string(files[filepath.Join("services", "llm-tool", "linux", "llm-tool.service")])
	const prefix = "ExecStopPost=+/bin/sh -c '"
	start := strings.Index(unit, prefix)
	if start < 0 {
		t.Fatalf("missing ExecStopPost in unit:\n%s", unit)
	}
	systemdBody := strings.TrimSuffix(strings.SplitN(unit[start+len(prefix):], "\n", 2)[0], "'")
	systemdBody = strings.ReplaceAll(systemdBody, "$$", "$")

	extractFunction := func(path, name string) string {
		content := string(files[filepath.Join("services", "llm-tool", filepath.FromSlash(path))])
		idx := strings.Index(content, name+"() {")
		if idx < 0 {
			t.Fatalf("missing %s in %s:\n%s", name, path, content)
		}
		end := strings.Index(content[idx:], "\n}\n")
		if end < 0 {
			t.Fatalf("unterminated %s in %s", name, path)
		}
		return content[idx:idx+end+3] + "\n" + name + "\n"
	}

	deadOutput, err := exec.Command(sh, "-c", "echo $$").Output()
	if err != nil {
		t.Fatal(err)
	}
	deadPID := strings.TrimSpace(string(deadOutput))

	runHook := func(t *testing.T, script, runtimePath, markerContent, jobType string) bool {
		t.Helper()
		dir := t.TempDir()
		binDir := filepath.Join(dir, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		logFile := filepath.Join(dir, "stopped")
		markerFile := filepath.Join(dir, "updating")
		setupMarker := ""
		if markerContent != "" {
			setupMarker = "printf '%b' \"" + markerContent + "\" > '" + filepath.ToSlash(markerFile) + "'\n"
		}
		stubs := map[string]string{
			"service":    "#!/bin/sh\nif [ \"$2\" = onestatus ]; then exit 0; fi\nif [ \"$2\" = onestop ]; then echo \"$*\" >> '" + filepath.ToSlash(logFile) + "'; fi\n",
			"rc-service": "#!/bin/sh\necho \"$*\" >> '" + filepath.ToSlash(logFile) + "'\n",
			"systemctl":  "#!/bin/sh\nif [ \"$1\" = list-jobs ]; then if [ -n '" + jobType + "' ]; then echo \"42 llm-tool.service " + jobType + " running\"; fi; exit 0; fi\necho \"$*\" >> '" + filepath.ToSlash(logFile) + "'\n",
		}
		for name, body := range stubs {
			stubPath := filepath.Join(binDir, name)
			if err := os.WriteFile(stubPath, []byte(body), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		replaced := strings.ReplaceAll(script, runtimePath, filepath.ToSlash(markerFile))
		fullScript := setupMarker + replaced
		if output, err := exec.Command(sh, "-n", "-c", replaced).CombinedOutput(); err != nil {
			t.Fatalf("hook syntax check failed: %v\n%s\nscript:\n%s", err, output, replaced)
		}
		command := exec.Command(sh, "-c", fullScript)
		command.Env = []string{"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH")}
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("hook failed: %v\n%s\nscript:\n%s", err, output, fullScript)
		}
		_, err := os.Stat(logFile)
		return err == nil
	}

	hooks := []struct {
		name        string
		script      string
		runtimePath string
		isSystemd   bool
	}{
		{"freebsd", extractFunction("freebsd/llm_tool", "llm_tool_poststop"), "/var/run/llm-tool-update/updating", false},
		{"openrc", extractFunction("alpine/llm-tool.initd", "stop_post"), "/run/llm-tool-update/updating", false},
		{"systemd", systemdBody, "/run/llm-tool-update/updating", true},
	}
	cases := []struct {
		name   string
		marker string
		job    string
		want   bool
	}{
		{"manual stop", "", "stop", true},
		{"live agent update", "$$\\nagent\\n", "stop", false},
		{"live cli update", "$$\\ncli\\n", "stop", false},
		{"dead pid marker", deadPID + "\\nagent\\n", "stop", true},
		{"zero pid marker", "0\\nagent\\n", "stop", true},
		{"garbage marker", "bad\\nagent\\n", "stop", true},
		{"systemd restart", "", "restart", false},
		{"systemd crash", "", "", false},
	}
	for _, hook := range hooks {
		for _, tc := range cases {
			if !hook.isSystemd && (tc.name == "systemd restart" || tc.name == "systemd crash") {
				continue
			}
			got := runHook(t, hook.script, hook.runtimePath, tc.marker, tc.job)
			if got != tc.want {
				t.Errorf("%s / %s: stopped updater = %v, want %v", hook.name, tc.name, got, tc.want)
			}
		}
	}
}

func keys(files map[string][]byte) []string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, filepath.ToSlash(name))
	}
	return names
}
