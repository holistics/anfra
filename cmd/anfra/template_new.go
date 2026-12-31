package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/shared/jsonkit"
)

// templateNewResult is template new's result.
type templateNewResult struct {
	Message  string   `json:"message"`
	Template string   `json:"template" doc:"the new template's folder, absolute"`
	ID       string   `json:"id,omitempty" doc:"the template's ID, which featured.json lists it by. Empty when the repo isn't on GitHub yet"`
	Files    []string `json:"files" doc:"the files new wrote, by path in the template"`
	// folder is the template's, in the repo, slash-separated.
	folder string
}

func newTemplateNewCmd() *cobra.Command {
	var example bool
	cmd := &cobra.Command{
		Use:     "new <folder>",
		Short:   "Add a template to a templates repo",
		Example: "  anfra template new ecommerce-overview\n  anfra template new ecommerce-overview --example",
		Long: "Add a template to the templates repo: a new folder with anfra-template.json, a placeholder preview.png and\n" +
			"an empty apps/. new adds the template's ID to featured.json, from the repo's origin remote on GitHub.\n" +
			"Run it in a templates repo, which `anfra template init` sets up, and name a folder that doesn't exist.\n\n" +
			"--example fills the template with the e-commerce sample, downloaded from github.com/" + sampleRepo + ":\n" +
			"its models, datasets and DuckDB data, the data source, and its dashboard as a declarative app, with the\n" +
			"manifest listing the app and describing the metrics it uses. `anfra serve` and `anfra template check`\n" +
			"run on it as it is.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := newTemplate(cmd.Context(), args[0], example)
			if err != nil {
				return err
			}
			if res.ID == "" {
				printWarning(cmd.ErrOrStderr(), "template_not_featured", "featured.json doesn't list the template, because the repo has no origin remote on GitHub, which template IDs start with. "+
					"Push the repo to GitHub, then add "+filepath.ToSlash(filepath.Join("<owner>/<repo>", res.folder))+" to featured.json.")
			}
			return writeResult(cmd, res)
		},
	}
	cmd.Flags().BoolVar(&example, "example", false, "fill the template with the e-commerce sample's modeling, data and dashboard")
	markPrettyOutput(cmd)
	resultIs[templateNewResult](cmd)
	return cmd
}

// newTemplate writes a template into folder, in a templates repo, and lists
// it in featured.json when the repo's ID is known. With example, the
// template is the e-commerce sample's, downloaded before anything is written.
func newTemplate(ctx context.Context, folder string, example bool) (templateNewResult, error) {
	res := templateNewResult{Files: []string{}}
	abs, err := filepath.Abs(folder)
	if err != nil {
		return res, err
	}
	repo, ok := templatesRepoAbove(filepath.Dir(abs))
	if !ok {
		return res, clierr.Precondition("%s isn't in a templates repo, because no folder above it has featured.json. Set one up with `anfra template init`, then run `anfra template new` in it.", folder)
	}
	if _, err := os.Lstat(abs); err == nil {
		return res, clierr.Precondition("%s exists. Name a new folder for the template.", folder)
	}
	rel, err := filepath.Rel(repo, abs)
	if err != nil {
		return res, err
	}
	res.folder, res.Template = filepath.ToSlash(rel), abs
	if _, err := releaseAsset(res.folder + "@0.0.0"); err != nil {
		return res, clierr.Precondition("%s can't be released, because a release's GitHub asset is named after the folder. Name the folder with letters, digits, and . - _ / only.", folder)
	}
	files, err := newTemplateFiles(ctx, path.Base(res.folder), example)
	if err != nil {
		return res, err
	}
	if err := os.MkdirAll(filepath.Join(abs, "apps"), 0o755); err != nil { //nolint:gosec // G301: a public template
		return res, err
	}
	for _, p := range slices.Sorted(maps.Keys(files)) {
		to := filepath.Join(abs, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil { //nolint:gosec // G301: a public template
			return res, err
		}
		if err := os.WriteFile(to, files[p], 0o644); err != nil { //nolint:gosec // G306: a public template
			return res, err
		}
		res.Files = append(res.Files, p)
	}
	if id, err := repoID(repo); err == nil {
		res.ID = id + "/" + res.folder
		if err := feature(repo, res.ID); err != nil {
			return res, err
		}
	}
	res.Message = fmt.Sprintf("Added the template %s. Add its apps under %s/apps/, list them in its anfra-template.json, then run `anfra template check %s`.", res.folder, folder, folder)
	if example {
		res.Message = fmt.Sprintf("Added the template %s, with the e-commerce sample. Run `anfra serve` in %s to see its app, and `anfra template check %s` to check it.", res.folder, folder, folder)
	}
	return res, nil
}

// templatesRepoAbove is the nearest folder from dir up with featured.json.
func templatesRepoAbove(dir string) (string, bool) {
	for d := dir; ; d = filepath.Dir(d) {
		if exists(filepath.Join(d, "featured.json")) {
			return d, true
		}
		if filepath.Dir(d) == d {
			return "", false
		}
	}
}

// newTemplateFiles are a new template's files, by path, titled after its
// folder's name.
func newTemplateFiles(ctx context.Context, name string, example bool) (map[string][]byte, error) {
	title, err := jsonkit.Marshal(templateTitle(name))
	if err != nil {
		return nil, err
	}
	preview, err := placeholderPreview()
	if err != nil {
		return nil, err
	}
	manifest := []byte(`{
  "title": "",
  "description": "",
  "version": "0.0.0",
  "category": "dashboard",
  "apps": [],
  "network": []
}
`)
	files := map[string][]byte{}
	if example {
		if files, err = exampleTemplateFiles(ctx); err != nil {
			return nil, err
		}
		manifest = templateRepoFile("example/anfra-template.json")
	}
	files["preview.png"] = preview
	files["anfra-template.json"] = bytes.Replace(manifest, []byte(`"title": ""`), append([]byte(`"title": `), title...), 1)
	return files, nil
}

// templateTitle is a title made of a folder's name: ecommerce-overview is
// Ecommerce Overview.
func templateTitle(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == ' ' })
	for i, w := range words {
		r, n := utf8.DecodeRuneInString(w)
		words[i] = string(unicode.ToUpper(r)) + w[n:]
	}
	return strings.Join(words, " ")
}

// placeholderPreview is a plain 2:1 preview.png, for the author to replace.
func placeholderPreview() ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, 1200, 600))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{R: 0xe5, G: 0xe7, B: 0xeb, A: 0xff}}, image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// templateDataSource is the e-commerce sample's data source, as a template
// commits it.
const templateDataSource = `# The template's data source: its DuckDB file, read-only and with no access
# outside it. It holds no credentials, so the template commits it.
data_sources:
` + sampleSource

// exampleTemplateFiles are the e-commerce sample's modeling and data, from
// the sample project anfra init --example downloads, with its data source
// and its dashboard as a declarative app.
func exampleTemplateFiles(ctx context.Context) (map[string][]byte, error) {
	_, sample, err := fetchSample(ctx)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{
		".anfra/data_sources.yml": []byte(templateDataSource),
		"apps/overview.html":      templateRepoFile("example/overview.html"),
	}
	for _, f := range sample {
		if strings.HasPrefix(f.path, "models/") || strings.HasPrefix(f.path, "datasets/") || f.path == sampleData {
			files[f.path] = f.content
		}
	}
	return files, nil
}

// feature adds id to the end of repo's featured.json, unless it lists it.
func feature(repo, id string) error {
	p := filepath.Join(repo, "featured.json")
	content, err := os.ReadFile(p) //nolint:gosec // G304: the repo's own file
	if err != nil {
		return err
	}
	var featured []string
	if err := jsonkit.Unmarshal(content, &featured); err != nil {
		return clierr.Precondition("featured.json isn't a list of template IDs, so the template wasn't added to it: %v.", err)
	}
	if slices.Contains(featured, id) {
		return nil
	}
	body, err := jsonkit.MarshalIndent(append(featured, id))
	if err != nil {
		return err
	}
	return os.WriteFile(p, append(body, '\n'), 0o644) //nolint:gosec // G306: a public file
}
