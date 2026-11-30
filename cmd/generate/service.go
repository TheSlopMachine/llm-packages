package main

import (
	"bytes"
	"embed"
	"fmt"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/TheSlopMachine/lifecycle/configuration"
	"github.com/TheSlopMachine/lifecycle/packaging"
)

// Service marks a server app built on the lifecycle framework. apps.json
// gives an empty object: the framework owns how the app serves, where its
// configuration file lives and the prefix of its variables. The generator
// records them in the release record for the package scripts and the Nix
// flake.
type Service struct {
	Arguments         []string `json:"arguments"`
	ConfigurationFile string   `json:"configuration_file"`
	EnvironmentPrefix string   `json:"environment_prefix"`
}

// newService returns the service of app name.
func newService(name string) *Service {
	return &Service{
		Arguments:         packaging.ServeArguments,
		ConfigurationFile: packaging.ConfigurationFileName,
		EnvironmentPrefix: configuration.Prefix(name),
	}
}

// servicePlatform holds the directories of one app on one platform.
type servicePlatform struct {
	Binaries      string
	Configuration string
	State         string
	Cache         string
}

func platformFor(name, goos, binaries string) (servicePlatform, error) {
	system, found := packaging.SystemDirectoriesFor(name, goos)
	if !found {
		return servicePlatform{}, fmt.Errorf("lifecycle defines no system directories on %s", goos)
	}
	return servicePlatform{
		Binaries:      binaries,
		Configuration: system.Configuration,
		State:         system.State,
		Cache:         system.Cache,
	}, nil
}

// configurationHeader is the packaged configuration file. The binary knows
// the defaults of a package install, so the file holds no settings: it
// only makes the instance a system one.
func configurationHeader(name string) string {
	return fmt.Sprintf("# Package configuration. The service and `sudo %[1]s` read this file.\n# `sudo %[1]s config list` shows every setting and its default.\n", name)
}

//go:embed templates
var templateFiles embed.FS

// Square brackets keep the templates readable: shell and Nix use braces.
var serviceTemplates = template.Must(template.New("").Delims("[[", "]]").Funcs(template.FuncMap{
	"shell":   shellString,
	"systemd": systemdString,
	"join":    strings.Join,
}).ParseFS(templateFiles, "templates/*"))

type serviceData struct {
	Release
	Platform servicePlatform
	// Command is the binary path followed by the service arguments.
	Command string
	// Unit, OpenRCService, LogPath and RCName are the service names of the
	// packaging contract.
	Unit          string
	OpenRCService string
	LogPath       string
	RCName        string
	// PidFile holds the pid of the FreeBSD daemon supervisor.
	PidFile string
	// Restart adds a restart of a running service to an install script.
	Restart bool
}

// renderService adds the service files of one release to files. Releases
// without a service add nothing.
func renderService(release Release, files map[string][]byte) error {
	if release.Service == nil {
		return nil
	}
	directory := filepath.Join("services", release.Name)
	linux, err := platformFor(release.Name, "linux", "/usr/bin")
	if err != nil {
		return err
	}
	freebsd, err := platformFor(release.Name, "freebsd", "/usr/local/bin")
	if err != nil {
		return err
	}
	newData := func(platform servicePlatform, restart bool) serviceData {
		return serviceData{
			Release:       release,
			Platform:      platform,
			Command:       strings.Join(append([]string{platform.Binaries + "/" + release.Binary}, release.Service.Arguments...), " "),
			Unit:          packaging.SystemdUnit(release.Name),
			OpenRCService: packaging.OpenRCService(release.Name),
			LogPath:       packaging.OpenRCLogPath(release.Name),
			RCName:        packaging.RCService(release.Name),
			PidFile:       "/var/run/" + release.Name + "/" + release.Name + ".pid",
			Restart:       restart,
		}
	}

	for _, platformName := range []string{"linux", "freebsd"} {
		files[filepath.Join(directory, platformName, "configuration")] = []byte(configurationHeader(release.Name))
	}

	outputs := []struct {
		file     string
		template string
		data     serviceData
	}{
		{"linux/" + packaging.SystemdUnit(release.Name), "systemd.service", newData(linux, false)},
		{"linux/postinstall.sh", "systemd-postinstall.sh", newData(linux, false)},
		{"linux/preremove.sh", "systemd-preremove.sh", newData(linux, false)},
		{"linux/postremove.sh", "systemd-postremove.sh", newData(linux, false)},
		{"alpine/" + packaging.OpenRCService(release.Name) + ".initd", "openrc.initd", newData(linux, false)},
		{"alpine/preinstall.sh", "openrc-preinstall.sh", newData(linux, false)},
		{"alpine/postinstall.sh", "openrc-install.sh", newData(linux, false)},
		{"alpine/postupgrade.sh", "openrc-install.sh", newData(linux, true)},
		{"alpine/preremove.sh", "openrc-preremove.sh", newData(linux, false)},
		{"freebsd/" + packaging.RCService(release.Name), "freebsd.rc", newData(freebsd, false)},
		{"freebsd/post-install.sh", "freebsd-post-install.sh", newData(freebsd, false)},
	}
	for _, output := range outputs {
		var buffer bytes.Buffer
		if err := serviceTemplates.ExecuteTemplate(&buffer, output.template, output.data); err != nil {
			return fmt.Errorf("%s: %w", output.template, err)
		}
		files[filepath.Join(directory, filepath.FromSlash(output.file))] = buffer.Bytes()
	}
	return nil
}

// systemdString escapes the "%" specifier character of systemd unit files.
func systemdString(value string) string {
	return strings.ReplaceAll(value, "%", "%%")
}

// shellString quotes a value as a single-quoted sh literal.
func shellString(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
