package main

import (
	"embed"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/felipeolliveira/ssm-helper/internal/msg"
)

// The tray menu and the notifications show text without the frontend, from
// the same dictionaries it uses.
//
//go:embed frontend/src/i18n/locales/*.json
var localeFiles embed.FS

const fallbackLanguage = "en"

type dictionary struct {
	UI struct {
		Tray map[string]string `json:"tray"`
	} `json:"ui"`
	Messages map[string]string `json:"messages"`
}

func loadDictionary(lang string) dictionary {
	if lang == "" {
		lang = fallbackLanguage
	}
	var d dictionary
	data, err := localeFiles.ReadFile("frontend/src/i18n/locales/" + lang + ".json")
	if err == nil {
		err = json.Unmarshal(data, &d)
	}
	if err != nil && lang != fallbackLanguage {
		return loadDictionary(fallbackLanguage)
	}
	return d
}

var textParam = regexp.MustCompile(`\{(\w+)\}`)

// tray returns a text of the "ui.tray" section, or its key when missing.
func (d dictionary) tray(key string) string {
	if text, ok := d.UI.Tray[key]; ok {
		return text
	}
	return key
}

// message translates a message without its technical detail.
func (d dictionary) message(m msg.Message) string {
	text, ok := d.Messages[m.Code]
	if !ok {
		return m.Code
	}
	text = textParam.ReplaceAllStringFunc(text, func(p string) string { return m.Params[p[1:len(p)-1]] })
	return strings.TrimRight(text, " :")
}
