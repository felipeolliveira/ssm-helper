// Package settings keeps the app preferences that are not part of an
// environment: the selected environment, screen options and the appearance.
// They are stored in ssm-helper.json next to the executable, so the app stays portable.
package settings

import (
	"errors"
	"os"
	"path/filepath"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/felipeolliveira/ssm-helper/internal/jsonfile"
	"github.com/felipeolliveira/ssm-helper/internal/msg"
)

const (
	FileName = "ssm-helper.json"
	// LegacyFileName is the previous name, read when FileName does not exist yet.
	LegacyFileName = "ssm-helper.settings.json"
)

// Languages the frontend has dictionaries for.
var Languages = []string{"pt-BR", "en"}

// What closing the window does.
const (
	CloseAsk  = "ask"  // asks every time
	CloseTray = "tray" // keeps the app running in the tray
	CloseQuit = "quit" // closes the app and its tunnels
)

var CloseActions = []string{CloseAsk, CloseTray, CloseQuit}

type Settings struct {
	// ActiveEnv is the selected environment name; env.DefaultName is env.json.
	ActiveEnv string `json:"activeEnv"`
	// Language is one of Languages, or empty to follow the Windows language.
	Language string `json:"language"`
	// HideSensitive masks accounts, hosts and domains on screen.
	HideSensitive bool `json:"hideSensitive"`
	// OpenChromeOnConnect opens Chrome when a tunnel with domains or URLs is ready.
	OpenChromeOnConnect bool `json:"openChromeOnConnect"`
	// CheckUpdates looks for a newer release on GitHub (release builds only).
	CheckUpdates bool `json:"checkUpdates"`
	// KeepTunnelsActive keeps SSM from ending tunnels that are idle. Off by
	// default: the idle timeout can be a security policy of the AWS account.
	KeepTunnelsActive bool `json:"keepTunnelsActive"`
	// CloseAction is what closing the window does, one of CloseActions.
	CloseAction string `json:"closeAction"`
	// Notifications tells when a tunnel is lost and cannot reconnect.
	Notifications bool       `json:"notifications"`
	Appearance    Appearance `json:"appearance"`
}

// Default uses env.json, shows all data, opens Chrome on connect, checks
// for updates, asks what closing the window does, notifies about lost tunnels
// and uses the ssm-dark palette. Idle tunnels are not kept open.
func Default() Settings {
	return Settings{OpenChromeOnConnect: true, CheckUpdates: true, CloseAction: CloseAsk, Notifications: true, Appearance: DefaultAppearance()}
}

// Source tells where Load read the settings from.
type Source int

const (
	SourceNone Source = iota
	SourceFile
	SourceLegacyFile
)

// Load reads FileName (or LegacyFileName) from dir. Missing files give the
// defaults; problems in the file are returned and the affected values fall
// back to the defaults.
func Load(dir string) (Settings, []msg.Message, Source, error) {
	s := Default()
	source := SourceFile
	data, err := os.ReadFile(filepath.Join(dir, FileName))
	if errors.Is(err, os.ErrNotExist) {
		source = SourceLegacyFile
		data, err = os.ReadFile(filepath.Join(dir, LegacyFileName))
		if errors.Is(err, os.ErrNotExist) {
			return s, nil, SourceNone, nil
		}
	}
	if err != nil {
		return s, nil, source, err
	}
	root, err := jsonfile.Parse(data)
	if err != nil {
		return s, nil, source, err
	}
	s.ActiveEnv = firstField(root, "activeEnv", "ACTIVE_CONFIG")
	s.Language = ValidLanguage(jsonfile.Field(root, "language"))
	s.HideSensitive = jsonfile.Bool(root, "hideSensitive", s.HideSensitive)
	s.OpenChromeOnConnect = jsonfile.Bool(root, "openChromeOnConnect", s.OpenChromeOnConnect)
	s.CheckUpdates = jsonfile.Bool(root, "checkUpdates", s.CheckUpdates)
	s.KeepTunnelsActive = jsonfile.Bool(root, "keepTunnelsActive", s.KeepTunnelsActive)
	if action := jsonfile.Field(root, "closeAction"); slices.Contains(CloseActions, action) {
		s.CloseAction = action
	}
	s.Notifications = jsonfile.Bool(root, "notifications", s.Notifications)
	appearance, problems := ParseAppearance(jsonfile.Lookup(root, "appearance"))
	if len(problems) == 0 {
		s.Appearance = appearance
	}
	return s, problems, source, nil
}

// ValidLanguage returns lang when it is supported, or empty.
func ValidLanguage(lang string) string {
	for _, l := range Languages {
		if l == lang {
			return lang
		}
	}
	return ""
}

// ValidateAppearance returns the problems of an appearance edited in the GUI.
func ValidateAppearance(a Appearance) ([]msg.Message, error) {
	data, err := jsonfile.Encode(&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{
		jsonfile.Key("appearance"), marshalAppearance(a),
	}})
	if err != nil {
		return nil, err
	}
	root, err := jsonfile.Parse(data)
	if err != nil {
		return nil, err
	}
	_, problems := ParseAppearance(jsonfile.Lookup(root, "appearance"))
	return problems, nil
}

// Save writes the settings to FileName in dir.
func Save(dir string, s Settings) error {
	root := jsonfile.Strings("activeEnv", s.ActiveEnv, "language", s.Language, "closeAction", s.CloseAction)
	root.Content = append(root.Content,
		jsonfile.Key("hideSensitive"), jsonfile.BoolValue(s.HideSensitive),
		jsonfile.Key("openChromeOnConnect"), jsonfile.BoolValue(s.OpenChromeOnConnect),
		jsonfile.Key("checkUpdates"), jsonfile.BoolValue(s.CheckUpdates),
		jsonfile.Key("keepTunnelsActive"), jsonfile.BoolValue(s.KeepTunnelsActive),
		jsonfile.Key("notifications"), jsonfile.BoolValue(s.Notifications),
		jsonfile.Key("appearance"), marshalAppearance(s.Appearance),
	)
	data, err := jsonfile.Encode(root)
	if err != nil {
		return err
	}
	return jsonfile.WriteAtomic(filepath.Join(dir, FileName), data, false)
}
