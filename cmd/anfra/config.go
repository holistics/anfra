package main

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/cloudapi"
	"github.com/holistics/anfra/internal/repoconfig"
	"github.com/holistics/anfra/shared/jsonkit"
	shared "github.com/holistics/anfra/shared/repoconfig"
)

// setByDefault is a setting's set_by when no file sets it.
const setByDefault = "default"

// configSetting is a setting as the repo runs with it on this machine.
type configSetting struct {
	Key   string `json:"key" doc:"the setting's key, such as query.cache.enabled"`
	Value any    `json:"value" doc:"its value on this machine: a string, a boolean, or a list of strings. null when nothing sets it and it has no default."`
	SetBy string `json:"set_by" doc:"what set it: \".anfra/config.yml\", \".anfra/config.local.yml\", which wins, or \"default\""`
}

type configShowResult struct {
	Message  string          `json:"message" doc:"the outcome, in a sentence"`
	Settings []configSetting `json:"settings" doc:"every setting of the repo"`
	Schema   map[string]any  `json:"schema,omitempty" doc:"the JSON Schema of .anfra/config.yml, with each setting's title, description, default, and the values it takes. Only with --with-schema."`
}

type configChangeResult struct {
	Message string `json:"message" doc:"the outcome, in a sentence"`
	// The setting as it is after the change, as configSetting has it.
	Key          string   `json:"key" doc:"the setting's key"`
	Value        any      `json:"value" doc:"its value on this machine after the change. null when nothing sets it and it has no default."`
	SetBy        string   `json:"set_by" doc:"what sets it after the change: \".anfra/config.yml\", \".anfra/config.local.yml\", which wins, or \"default\""`
	NeedsRestart bool     `json:"needs_restart" doc:"whether a running anfra serve uses the change only once it restarts"`
	Hints        []string `json:"hints,omitempty" doc:"what to do next, if anything"`
}

// newConfigCmd reads and changes the repo's settings file. It is a CLI command
// only, never an op, as init is: it writes a file on this machine.
func newConfigCmd() *cobra.Command {
	config := &cobra.Command{
		Use:   "config",
		Short: "Show and change this repo's settings, in .anfra/config.yml",
		Long: "Show and change this repo's settings, in .anfra/config.yml, such as the time zone its queries use\n" +
			"and the plugins its Data Apps have.",
	}
	var withSchema bool
	show := &cobra.Command{
		Use:   "show",
		Short: "Show this repo's settings, and what set each one",
		Long: "Show every setting of this repo with the value it has on this machine, and what set it: the repo's\n" +
			".anfra/config.yml, your own .anfra/config.local.yml, or anfra's default.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := configRepoDir()
			if err != nil {
				return err
			}
			settings, err := readSettings(dir)
			if err != nil {
				return err
			}
			res := configShowResult{Settings: settings}
			set := 0
			for _, s := range settings {
				if s.SetBy != setByDefault {
					set++
				}
			}
			res.Message = fmt.Sprintf("This repo sets %d of its %d settings. The others have anfra's defaults.", set, len(settings))
			if withSchema {
				res.Schema = shared.JSONSchema()
			}
			return writeResult(cmd, res)
		},
	}
	show.Flags().BoolVar(&withSchema, "with-schema", false, "also give the JSON Schema of the settings: what each one does, and the values it takes")
	set := &cobra.Command{
		Use:   "set <key> <value>...",
		Short: "Set one of this repo's settings",
		Long: "Set one of this repo's settings in .anfra/config.yml, and leave the rest of the file as it is, comments\n" +
			"included. A setting that is a list takes several values, which replace the whole list. A value that the\n" +
			"setting doesn't take, or that contradicts another setting, is refused, and the file isn't changed.\n\n" +
			"`anfra config show --with-schema` gives each setting's key and the values it takes.",
		Example: "  anfra config set query.default.input.timezone Asia/Ho_Chi_Minh\n" +
			"  anfra config set apps.allow_origins https://cdn.example.com https://api.example.com",
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			key := shared.Key(args[0])
			value, err := settingValue(key, args[1:])
			if err != nil {
				return err
			}
			return changeSetting(cmd, key, value)
		},
	}
	unset := &cobra.Command{
		Use:   "unset <key>",
		Short: "Take one of this repo's settings back to anfra's default",
		Long: "Remove one of this repo's settings from .anfra/config.yml, so that it has anfra's default again. The rest\n" +
			"of the file stays as it is, comments included.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			key := shared.Key(args[0])
			if _, ok := shared.SpecOf(key); !ok {
				return unknownSetting(key)
			}
			return changeSetting(cmd, key, nil)
		},
	}
	resultIs[configShowResult](show)
	resultIs[configChangeResult](set)
	resultIs[configChangeResult](unset)
	for _, c := range []*cobra.Command{show, set, unset} {
		markPrettyOutput(c)
		config.AddCommand(c)
	}
	return config
}

func configRepoDir() (string, error) {
	dir, ok := anfraRepoDir()
	if !ok {
		return "", clierr.Precondition("This folder isn't an anfra repo, so it has no settings. Run the command in a repo's folder, or run `anfra init` here first.")
	}
	return dir, nil
}

// readSettings is every setting of the repo at dir, as it runs on this machine.
func readSettings(dir string) ([]configSetting, error) {
	if _, err := repoconfig.Read(dir); err != nil {
		return nil, clierr.Precondition("Can't read this repo's settings: %v.", err)
	}
	repos, own, err := repoconfig.ReadLayers(dir)
	if err != nil {
		return nil, err
	}
	var settings []configSetting
	for _, key := range shared.Keys() {
		spec, _ := shared.SpecOf(key)
		s := configSetting{Key: key.String(), Value: spec.Default, SetBy: setByDefault}
		for _, layer := range []struct {
			file string
			sets []shared.Setting
		}{{repoconfig.RelPath, repos}, {shared.LocalFilePath, own}} {
			for _, set := range layer.sets {
				if set.Key != key {
					continue
				}
				s.SetBy = layer.file
				if err := jsonkit.Unmarshal(set.Value, &s.Value); err != nil {
					return nil, err
				}
			}
		}
		settings = append(settings, s)
	}
	return settings, nil
}

// settingValue is args, as typed, as a value of the type key takes: a bool, a
// string, or a []string.
func settingValue(key shared.Key, args []string) (any, error) {
	schema := shared.SettingSchema(key)
	if schema == nil {
		return nil, unknownSetting(key)
	}
	if schema["type"] == "array" {
		return args, nil
	}
	if len(args) > 1 {
		return nil, refused(key.String(), "invalid", fmt.Sprintf("%s takes one value, not %d.", key, len(args)))
	}
	if schema["type"] == "boolean" {
		on, err := strconv.ParseBool(args[0])
		if err != nil {
			return nil, refused(key.String(), "invalid", fmt.Sprintf("Set %s to true or false, not %q.", key, args[0]))
		}
		return on, nil
	}
	if key == "org.url" {
		org, err := cloudapi.ParseOrg(args[0])
		if err != nil {
			return nil, refused(key.String(), "invalid", fmt.Sprintf("%q isn't an organization URL. Write one such as https://<server>/o/<org>.", args[0]))
		}
		return org.String(), nil
	}
	return args[0], nil
}

// unknownSetting is the error for a key that names no setting.
func unknownSetting(key shared.Key) error {
	_, broken := shared.Layer([]shared.Setting{{Key: key, Value: []byte(`""`)}})
	return refused(key.String(), "invalid", broken[0].Err.Error())
}

// changeSetting sets key to value in the repo's settings file, or unsets it when
// value is nil, and writes the setting as it is then.
func changeSetting(cmd *cobra.Command, key shared.Key, value any) error {
	dir, err := configRepoDir()
	if err != nil {
		return err
	}
	var written []byte
	if value != nil {
		if written, err = jsonkit.Marshal(value); err != nil {
			return err
		}
	}
	if err := repoconfig.CheckChange(dir, key, written); err != nil {
		return refused(key.String(), "invalid", err.Error())
	}
	res := configChangeResult{Message: fmt.Sprintf("Set %s in %s.", key, repoconfig.RelPath), NeedsRestart: key.Within("query")}
	if value != nil {
		err = repoconfig.Set(repoconfig.Path(dir), key, value)
	} else {
		res.Message = fmt.Sprintf("%s is no longer set in %s.", key, repoconfig.RelPath)
		err = repoconfig.Unset(repoconfig.Path(dir), key)
	}
	if err != nil {
		return clierr.Precondition("%v.", err)
	}
	settings, err := readSettings(dir)
	if err != nil {
		return err
	}
	for _, s := range settings {
		if s.Key == key.String() {
			res.Key, res.Value, res.SetBy = s.Key, s.Value, s.SetBy
		}
	}
	if res.SetBy == shared.LocalFilePath {
		res.Hints = append(res.Hints, fmt.Sprintf("This machine keeps its own value, because %s sets %s too.", shared.LocalFilePath, key))
	}
	if res.NeedsRestart {
		res.Hints = append(res.Hints, "If `anfra serve` is running, restart it to use the change.")
	}
	return writeResult(cmd, res)
}
