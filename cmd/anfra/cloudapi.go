package main

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/holistics/anfra/internal/cliauth"
	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/cliui"
	"github.com/holistics/anfra/internal/cloudapi"
	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/logkit"
)

// cloudCredential is how cloudapi signs its calls to org: the login `anfra
// auth login` saved. Tests replace it.
var cloudCredential = (cliauth.Manager{}).Authorize

func newCloudapiCmd() *cobra.Command {
	var (
		orgFlag, inputPath string
		typedFields        []string
		rawFields          []string
		yes                bool
	)
	cmd := &cobra.Command{
		Use:   "cloudapi [<op> | <group>]",
		Short: "Call an op of your org's anfra-cloud API, signed in with your saved login",
		Long: "Call an op of your org's anfra-cloud API, such as data_sources.list, and print its answer as\n" +
			"the server sent it. The call is signed with the login `anfra auth login` saved for the org.\n\n" +
			"Without an op, it lists the org's groups of ops, and with a group, such as data_sources, the\n" +
			"group's ops: those your login can call, as the server lists them. With an op, --schema prints\n" +
			"the op's input and output, as JSON Schema, instead of calling it.\n\n" +
			"Which ops: those of the API this anfra was built with, and newer ones the org's server\n" +
			"describes. Ops only a browser can call, such as sessions.create, are refused.\n\n" +
			"Which org: --org, else the org this repo publishes to (.anfra/config.yml org.url), else the\n" +
			"one org you're signed in to.\n\n" +
			"The input is the op's JSON body, {} when none is given. --input gives the whole body, as YAML\n" +
			"or JSON, from a file or from stdin (-). Each --raw-field (-f) sets a field to a string, and\n" +
			"each --field (-F) to a typed value: a number, true, false, null, or any JSON value, else the\n" +
			"text as a string. --field's @<file> reads the value from a file, as YAML or JSON, and @- from\n" +
			"stdin. A field is named by its path, such as connection.host, and fields are set over --input.\n\n" +
			"An op that may delete or overwrite asks first, at a terminal. Pass --yes to run it without\n" +
			"asking, which is needed without a terminal.\n\n" +
			"Its result is the op's answer, or the server's list of groups or ops. A failure is the server's\n" +
			"error, with its code.",
		Example: "  anfra cloudapi\n" +
			"  anfra cloudapi data_sources\n" +
			"  anfra cloudapi data_sources.list\n" +
			"  anfra cloudapi repos.list_files -f revision=acme@91b2e4f --jq '.files[].path'\n" +
			"  anfra cloudapi core.query --input query.yml --json\n" +
			"  anfra cloudapi core.query --schema\n" +
			"  anfra cloudapi data_sources.delete -f name=old --yes",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			var name string
			if len(args) == 1 {
				name = args[0]
				if !opOrGroupName.MatchString(name) {
					return refused("op", "invalid", fmt.Sprintf("%q isn't the name of an op or a group, such as data_sources.list or data_sources.", name))
				}
			}
			isOp := strings.Contains(name, ".") // a group's name has no dot
			if output.schema && !isOp {
				if name != "" {
					return flagViolated("--schema", fmt.Sprintf("--schema describes an op, such as %s.list, not a group.", name))
				}
				s, err := schemaOf(cmd) // the command itself
				if err != nil {
					return err
				}
				return writeStructured(cmd.OutOrStdout(), s)
			}

			// What can be told without the server: an op this anfra knows,
			// and the input.
			op, known := cloudapi.Op{}, false
			var body jsontext.Value
			if isOp {
				var err error
				if op, known, err = cloudapi.KnownOp(name); err != nil {
					return err
				}
				if known && !op.AcceptsBearer {
					return refused("op", "unsupported", fmt.Sprintf("%s can be called only from a browser signed in to the org, not with anfra's login.", name))
				}
				if known && output.schema {
					return writeStructured(cmd.OutOrStdout(), opSchema(cmd, op))
				}
				if !output.schema {
					if body, err = cloudapiInput(inputPath, rawFields, typedFields, cmd.InOrStdin()); err != nil {
						return err
					}
				}
			}

			terminal := newAuthTerminal(cmd.InOrStdin(), cmd.ErrOrStderr())
			logger, closeLog := repoLog()
			defer closeLog()
			org, client, err := cloudapiClient(ctx, orgFlag, terminal, cmd.ErrOrStderr(), logger)
			if err != nil {
				return err
			}
			if !isOp {
				listing, err := client.Ops(ctx, name)
				if err != nil {
					return err
				}
				return renderTo(listing, "application/json", cmd.OutOrStdout())
			}
			if !known {
				if op, err = describeOp(ctx, client, org, name); err != nil {
					return err
				}
				if output.schema {
					return writeStructured(cmd.OutOrStdout(), opSchema(cmd, op))
				}
			}
			if op.Destructive && !yes {
				if err := confirmDestructive(ctx, terminal, op, org); err != nil {
					return err
				}
			}
			started := time.Now()
			answer, err := client.Call(ctx, op.Name, body)
			if logger != nil {
				code := "ok"
				if err != nil {
					code = apperr.From(err).Code.String()
					if ce, isServers := errors.AsType[*cloudapi.Error](err); isServers {
						code = ce.Response.Code
					}
				}
				logger.InfoContext(ctx, "Called an op of the org's server", logkit.EventKey, eventCloudapiCalled,
					"op", op.Name, "org", org.String(), "code", code, "took", time.Since(started).Round(time.Millisecond).String())
			}
			if err != nil {
				return err
			}
			return renderTo(answer, "application/json", cmd.OutOrStdout())
		},
	}
	markStructuredOutput(cmd)
	markInteractable(cmd) // whether to run an op that may delete or overwrite
	annotate(cmd, ownSchema, "true")
	f := cmd.Flags()
	f.StringVar(&orgFlag, "org", "", "the org to call, by its address, https://<server>/o/<org>, where https:// may be left out (default: this repo's org, else the one org you're signed in to)")
	f.StringVar(&inputPath, "input", "", "the op's whole input, as YAML or JSON, from this file, or from stdin with -")
	f.StringArrayVarP(&rawFields, "raw-field", "f", nil, "set a field of the input to a string, as <path>=<text>")
	f.StringArrayVarP(&typedFields, "field", "F", nil, "set a field of the input to a typed value, as <path>=<value>: JSON, else a string; @<file> reads it from a file, @- from stdin")
	f.BoolVarP(&yes, "yes", "y", false, "run an op that may delete or overwrite without asking")
	return cmd
}

// opOrGroupName is the shape of an op's name, data_sources.list, or a
// group's, data_sources.
var opOrGroupName = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)

// opSchema is --schema for op: its input and output, as the contract or the
// org's server describe them. Each input field is set with -f or -F, by its
// path.
func opSchema(cmd *cobra.Command, op cloudapi.Op) commandSchema {
	return commandSchema{
		Command: cmd.CommandPath() + " " + op.Name,
		Input:   orderSchema(op.Input, nil, nil),
		Output:  orderSchema(op.Output, nil, nil),
	}
}

// describeOp is an op this anfra doesn't know, as org's server describes it.
// An op the server can't describe, as when the server is older than its
// discovery, is taken as the safest op: one that may delete or overwrite.
func describeOp(ctx context.Context, client *cloudapi.Client, org cloudapi.Org, name string) (cloudapi.Op, error) {
	op, err := client.DescribeOp(ctx, name)
	if cloudapi.IsCode(err, cloudapi.CodeNotFound) {
		return op, refused("op", "unknown", fmt.Sprintf("Neither this anfra nor %s knows an op %q that you can call. Check its name, or list the ops you can call with `anfra cloudapi`.", org, name))
	}
	if _, isServers := errors.AsType[*cloudapi.Error](err); isServers || output.schema {
		return op, err // the server's answer, such as unauthenticated; or nothing to describe
	}
	if err != nil {
		return cloudapi.Op{Name: name, Destructive: true, AcceptsBearer: true}, nil
	}
	return op, nil
}

// cloudapiClient is a client of the org to call (cloudapiOrg), signed with its
// login.
func cloudapiClient(ctx context.Context, address string, terminal *authTerminal, errOut io.Writer, logger *slog.Logger) (cloudapi.Org, *cloudapi.Client, error) {
	org, err := cloudapiOrg(ctx, address)
	if err != nil {
		return org, nil, err
	}
	authorize, err := cloudCredential(ctx, org)
	if err != nil {
		return org, nil, err
	}
	progress := io.Discard
	if terminal.interactive {
		progress = errOut
	}
	return org, cloudapi.NewClient(org, cloudapi.ClientOptions{
		Authorize: authorize,
		UserAgent: "anfra/" + meta.Version,
		Logger:    logger,
		Waiting: func(_ string, wait time.Duration) {
			cliui.NewPrinter(progress).Step("%s asked anfra to slow down. anfra will try again in %s…", org, wait.Round(time.Second))
		},
	}), nil
}

// cloudapiOrg is the org to call: --org's, else the repo's, else the one
// signed in to.
func cloudapiOrg(ctx context.Context, address string) (cloudapi.Org, error) {
	if address != "" {
		org, err := cloudapi.ParseOrgAddress(address)
		if err != nil {
			return org, refused("--org", "invalid", fmt.Sprintf("--org: %v.", err))
		}
		return org, nil
	}
	repoOrg, err := statusRepoOrg(".")
	if err != nil {
		return cloudapi.Org{}, err
	}
	if repoOrg != nil {
		return cloudapi.ParseOrg(*repoOrg)
	}
	logins, err := (cliauth.Manager{}).StoredLogins(ctx)
	if err != nil {
		return cloudapi.Org{}, err
	}
	switch len(logins) {
	case 0:
		return cloudapi.Org{}, apperr.New(clierr.OrgNotSet, "No org to call. Sign in to one with `anfra auth login`, or pass --org with the org's address, https://<server>/o/<org>.")
	case 1:
		return logins[0].Org, nil
	}
	addresses := make([]string, len(logins))
	for i, l := range logins {
		addresses[i] = l.Org.String()
	}
	return cloudapi.Org{}, apperr.New(clierr.OrgNotSet, fmt.Sprintf("Pass --org to say which org to call, because you're signed in to several: %s.", strings.Join(addresses, ", ")))
}

// confirmDestructive asks whether to run op, which may delete or overwrite, on
// org; without a terminal to ask at, it refuses.
func confirmDestructive(ctx context.Context, terminal *authTerminal, op cloudapi.Op, org cloudapi.Org) error {
	if !terminal.interactive {
		return apperr.New(clierr.ConfirmationRequired, fmt.Sprintf("%s may delete or overwrite data in %s, so it needs your confirmation, and there's no terminal to ask at. Pass --yes to run it.", op.Name, org))
	}
	ask, _ := stdinQuestions(ctx, terminal.in, terminal.out)
	answer, _ := ask(fmt.Sprintf("%s may delete or overwrite data in %s. Run it?", op.Name, org), "yes", "no")
	if answer != 0 {
		return apperr.New(clierr.Interrupted, fmt.Sprintf("Didn't run %s.", op.Name))
	}
	return nil
}

// cloudapiInput is an op's input, a JSON object: --input's, if given, with
// each field of -f (rawFields) and -F (typedFields) set over it.
func cloudapiInput(inputPath string, rawFields, typedFields []string, stdin io.Reader) (jsontext.Value, error) {
	stdinRead := false
	read := func(flag, path string) ([]byte, error) {
		if path == "-" {
			if stdinRead {
				return nil, refused(flag, "invalid", "Only one value can come from stdin (-), but two were given.")
			}
			stdinRead = true
			return io.ReadAll(stdin)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, refused(flag, "invalid", fmt.Sprintf("Can't read %s: %v.", path, err))
		}
		return b, nil
	}
	body := map[string]any{}
	if inputPath != "" {
		raw, err := read("--input", inputPath)
		if err != nil {
			return nil, err
		}
		var v any
		if err := yaml.Unmarshal(raw, &v); err != nil {
			return nil, refused("--input", "invalid", fmt.Sprintf("The input isn't YAML or JSON: %v.", err))
		}
		switch v := v.(type) {
		case nil: // an empty file
		case map[string]any:
			body = v
		default:
			return nil, refused("--input", "invalid", "The input must be an object, with the op's fields, such as {\"name\": \"warehouse\"}.")
		}
	}
	given := map[string]bool{}
	set := func(flag, field string, value func(text string) (any, error)) error {
		path, text, ok := strings.Cut(field, "=")
		if !ok || path == "" {
			return refused(flag, "invalid", fmt.Sprintf("%s %q needs a field and its value, as <path>=<value>, such as name=warehouse.", flag, field))
		}
		if given[path] {
			return refused(flag, "invalid", fmt.Sprintf("The field %s is given twice. Give it once.", path))
		}
		given[path] = true
		v, err := value(text)
		if err != nil {
			return err
		}
		return setField(body, flag, path, v)
	}
	for _, field := range rawFields {
		if err := set("--raw-field", field, func(text string) (any, error) { return text, nil }); err != nil {
			return nil, err
		}
	}
	for _, field := range typedFields {
		err := set("--field", field, func(text string) (any, error) {
			if path, ok := strings.CutPrefix(text, "@"); ok {
				raw, err := read("--field", path)
				if err != nil {
					return nil, err
				}
				var v any
				if err := yaml.Unmarshal(raw, &v); err != nil {
					return nil, refused("--field", "invalid", fmt.Sprintf("%s isn't YAML or JSON: %v.", path, err))
				}
				return v, nil
			}
			var v any
			if jsonkit.Valid([]byte(text)) && jsonkit.Unmarshal([]byte(text), &v) == nil {
				return v, nil
			}
			return text, nil
		})
		if err != nil {
			return nil, err
		}
	}
	return jsonkit.Marshal(body)
}

// setField sets the field at path, dot-separated, of body to v, adding the
// objects on the way.
func setField(body map[string]any, flag, path string, v any) error {
	names := strings.Split(path, ".")
	obj := body
	for i, name := range names {
		if name == "" {
			return refused(flag, "invalid", fmt.Sprintf("The field path %q has an empty name. Separate names with single dots, such as connection.host.", path))
		}
		if i == len(names)-1 {
			obj[name] = v
			return nil
		}
		next, ok := obj[name].(map[string]any)
		if !ok {
			if _, taken := obj[name]; taken {
				return refused(flag, "invalid", fmt.Sprintf("Can't set %s, because %s isn't an object.", path, strings.Join(names[:i+1], ".")))
			}
			next = map[string]any{}
			obj[name] = next
		}
		obj = next
	}
	return nil
}
