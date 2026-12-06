package main

import (
	"os"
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
		"linux/llm-tool.service":         {"Description=Tool 100%%\n", "Wants=network-online.target llm-tool-updater.service\n", "ExecStart=/usr/bin/llm-tool serve --launched-by daemon\n", "User=llm-tool\n"},
		"linux/llm-tool-updater.service": {"Environment=LLM_TOOL_CONFIGURATION_FILE=/etc/llm-tool/.env\n", "ExecStart=/usr/bin/llm-tool update-agent\n", "Restart=always\n", "StartLimitIntervalSec=0\n"},
		"linux/postinstall.sh":           {"useradd --system --gid llm-tool --home-dir /var/lib/llm-tool", "chown llm-tool:llm-tool /etc/llm-tool /var/lib/llm-tool /var/cache/llm-tool /etc/llm-tool/.env\n", "systemctl try-restart llm-tool.service"},
		"linux/preremove.sh":             {"systemctl disable --now llm-tool.service\n", "systemctl stop llm-tool-updater.service\n"},
		"linux/postremove.sh":            {"systemctl daemon-reload"},
		"alpine/llm-tool.initd":          {"command=/usr/bin/llm-tool\n", "command_args='serve --launched-by daemon'\n", "export HOME=/var/lib/llm-tool\n", "output_log=/var/log/llm-tool/llm-tool.log\n", "want llm-tool-updater\n"},
		"alpine/llm-tool-updater.initd":  {"command=/usr/bin/llm-tool\n", "command_args='update-agent'\n", "respawn_max=0\n", "output_log=/var/log/llm-tool-updater.log\n", "export 'LLM_TOOL_CONFIGURATION_FILE=/etc/llm-tool/.env'\n"},
		"alpine/preinstall.sh":           {"adduser -S -D -H -h /var/lib/llm-tool"},
		"alpine/postinstall.sh":          {"chown llm-tool:llm-tool /var/lib/llm-tool /var/cache/llm-tool /etc/llm-tool/.env\n"},
		"alpine/postupgrade.sh":          {"rc-service --ifstarted llm-tool restart"},
		"alpine/preremove.sh":            {"rc-service --ifstarted llm-tool stop\n", "rc-service --ifstarted llm-tool-updater stop\n"},
		"freebsd/llm_tool":               {"name=llm_tool\n", "# REQUIRE: LOGIN NETWORKING llm_tool_updater\n", `llm_tool_env="HOME=/var/db/llm-tool"`, "-T llm-tool /usr/local/bin/llm-tool serve --launched-by daemon\"", "service llm_tool_updater onestatus >/dev/null 2>&1 || service llm_tool_updater onestart\n"},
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
}

func keys(files map[string][]byte) []string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, filepath.ToSlash(name))
	}
	return names
}
