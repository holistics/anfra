# Data App templates

Templates of [anfra](https://anfra.ai) Data Apps. Each folder with a `anfra-template.json` is a template. Install one into an anfra repo with:

```sh
anfra template add <owner>/<repo>/<folder>
```

This repo must be public on GitHub, because `anfra template add` downloads its `index.json` and its releases without logging in.

## A template's layout

```txt
<folder>/
  anfra-template.json        title, description, version, category, the apps, and what the fields mean
  preview.png                the gallery's preview, 2:1
  apps/*.html                the Data Apps
  models/, datasets/         the modeling the apps run on (optional)
  example-data/*.duckdb      the data the modeling reads (with the modeling)
  .anfra/data_sources.yml    the data source of that data (with the modeling)
```

`.anfra/data_sources.yml` is committed, with `git add -f` if a `.gitignore` ignores it, since a release ships only what git tracks. It must never hold credentials: `anfra template check` accepts only a DuckDB file under `example-data/`, opened read-only with external access off.

Start a template with `anfra template new <folder>`, or `anfra template new <folder> --example` for one with the e-commerce sample's modeling, data and dashboard.

## Working on a template

In the template's folder, `anfra serve` runs its apps on its own data, as in any anfra repo.

Write each app's queries in its app declaration, a `<script type="application/anfra-app">`, so `anfra template add` can map them onto a user's names. An app whose code builds its own queries names what it uses in a template params block, a `<script type="application/anfra-template-params">`. Give every column an alias, as `revenue: revenue`, and keep the folder to what a template holds: no README or notes inside it.

Check the template before you open a pull request:

```sh
anfra template check <folder>
```

The `templates` workflow runs the same check on every pull request.

To try a template in a data repo before you release it, add it from this folder on disk, from the data repo:

```sh
anfra template add ../<this repo>/<folder> --untrusted
```

`add` installs only releases of the official templates repo without `--untrusted`, since a template's apps run with the access of each person who opens them.

## Releasing a template

Release from the default branch, with a clean checkout:

```sh
anfra template release <folder> --bump minor
```

`release` checks the template, sets its version in `anfra-template.json`, builds `index.json`, and commits both in one commit, tagged `<folder>@<version>`. It pushes the tag, uploads the template's tarball to the tag's GitHub Release, then pushes the commit. It reads a GitHub token from `GITHUB_TOKEN`, or from `gh auth token`.

Or release from GitHub: open **Actions**, pick the **templates** workflow, click **Run workflow**, and enter the template's folder and the part of the version to raise. The button needs an anfra release that has `anfra template release`, so it fails until that release is out.

Never change a version in `anfra-template.json` by hand. On each push to the default branch, the workflow fails when a template's version isn't its latest release's.

If the default branch is protected, allow GitHub Actions to push to it, because the release commits the version and `index.json` there.
