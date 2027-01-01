package appserve

import (
	"context"
	"net/url"

	"github.com/holistics/anfra/internal/repoconfig"
	"github.com/holistics/anfra/shared/mcpapp"
)

// ChatPage is the page a chat app shows a Data App in, over MCP Apps (mcpapp.Tools.Page), as
// `pnpm build:web` built it into this binary. nil when it was built without it.
func (s *Server) ChatPage() []byte { return s.chatPage }

// ChatSource is the repo's Data Apps, for a chat app to open (mcpapp.Source): as their files are
// now, for the local user. Their links start with baseURL, where the caller reaches the server.
func (s *Server) ChatSource(baseURL string) mcpapp.Source {
	return chatSource{repoDir: s.opts.RepoDir, baseURL: baseURL}
}

type chatSource struct{ repoDir, baseURL string }

func (s chatSource) Read(ctx context.Context, path string) (mcpapp.DataApp, error) {
	content, err := DataApps{RepoDir: s.repoDir}.Definition(ctx, path)
	if err != nil {
		return mcpapp.DataApp{}, err
	}
	// Its page's URL has no .html.
	page := url.URL{Path: "/" + path[:len(path)-len(".html")]}
	return mcpapp.DataApp{Definition: content, Reader: LocalReader(), Link: s.baseURL + page.EscapedPath()}, nil
}

func (s chatSource) Paths(ctx context.Context) ([]string, error) {
	apps, err := DataApps{RepoDir: s.repoDir}.List(ctx)
	if err != nil {
		return nil, err
	}
	paths := make([]string, len(apps))
	for i, a := range apps {
		paths[i] = a.Path
	}
	return paths, nil
}

// AllowedOrigins reads the repo's settings on every call. Settings it can't use leave the Data
// Apps the SDK's own origins, as they do in a browser (Server.context).
func (s chatSource) AllowedOrigins(context.Context) ([]string, error) {
	conf, err := repoconfig.Read(s.repoDir)
	if err != nil {
		return nil, nil //nolint:nilerr // the browser's pages show the problem
	}
	return conf.AllowedOrigins(), nil
}
