package gqlplugin

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/mod/modfile"
)

// gqlgenxPath is the import path of gqlgen's adapter, whose package
// registers the reader generated code needs (decision 0173).
const gqlgenxPath = "github.com/syssam/velox/contrib/graphql/veloxgql/gqlgenx"

// gqlgenConfigs are the names gqlgen reads its configuration from, in its
// order.
var gqlgenConfigs = []string{".gqlgen.yml", "gqlgen.yml", "gqlgen.yaml"}

// checkGQLGenConfig refuses a gqlgen configuration that binds nothing from
// gqlgenx, so that a server built from it would not link gqlgenx and its
// reader: there generated code would read every column and batch nothing
// (decision 0173). The configuration is the first file of gqlgenConfigs in
// the generated package's directory or a directory above it, up to its
// module's root. The package's module is the one whose path is the longest
// prefix of outPath among the module that holds dir, the directory
// velox-graphql runs in, and the modules of its workspace (go.work, as the
// go command finds it). It refuses too when no module holds outPath or no
// configuration is found: then it cannot see that a server links gqlgenx,
// and an edge would read a row at a time with nothing but a log line to say
// so. gqlgenx=linked, which says the server links gqlgenx itself, skips the
// check.
func checkGQLGenConfig(dir, outPath string) error {
	root, rel, ok := packageModule(dir, outPath)
	if !ok {
		return fmt.Errorf("velox-graphql: %s is in no module of %s or its workspace, so velox-graphql cannot find the gqlgen configuration that would show a server links %s, whose reader batches generated code's edges; without it every edge reads one row at a time: run velox-graphql in the generated package's module, or link %q in the server's package (a blank import, or a call such as gqlgenx.Harden) and give velox-graphql the option gqlgenx=linked", outPath, dir, gqlgenxPath, gqlgenxPath)
	}
	pkgDir := filepath.Join(root, filepath.FromSlash(rel))
	for d := pkgDir; ; d = filepath.Dir(d) {
		for _, name := range gqlgenConfigs {
			path := filepath.Join(d, name)
			src, err := os.ReadFile(path)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return fmt.Errorf("velox-graphql: %w", err)
			}
			if bindsGQLGenx(src) {
				return nil
			}
			return fmt.Errorf("velox-graphql: %s binds nothing from %s, so a server built from it does not link the reader that gives generated code its fields and batches its edges, and every edge would read one row at a time: bind ID to %s.Int64ID (or Time to %s.Time), or link %q in the server's package (a blank import, or a call such as gqlgenx.Harden) and give velox-graphql the option gqlgenx=linked", path, gqlgenxPath, gqlgenxPath, gqlgenxPath, gqlgenxPath)
		}
		if d == root || filepath.Dir(d) == d {
			return fmt.Errorf("velox-graphql: no gqlgen configuration (%s) in %s or a directory above it up to %s, so velox-graphql cannot see that a server links %s, whose reader batches generated code's edges; without it every edge reads one row at a time: write the configuration there, binding ID to %s.Int64ID, or, when the server's configuration is elsewhere or the server links %q itself (a blank import, or a call such as gqlgenx.Harden), give velox-graphql the option gqlgenx=linked", strings.Join(gqlgenConfigs, ", "), pkgDir, root, gqlgenxPath, gqlgenxPath, gqlgenxPath)
		}
	}
}

// packageModule is the root of the module that holds the package outPath
// and the package's path below it: of the module that holds dir and the
// modules of dir's workspace, the one whose path is the longest prefix of
// outPath.
func packageModule(dir, outPath string) (root, rel string, ok bool) {
	var roots []string
	if r, ok := moduleRoot(dir); ok {
		roots = append(roots, r)
	}
	roots = append(roots, workspaceModules(dir)...)
	best := -1
	for _, r := range roots {
		src, err := os.ReadFile(filepath.Join(r, "go.mod"))
		if err != nil {
			continue
		}
		p := modulePath(src)
		var under string
		switch {
		case p == "":
			continue
		case outPath == p:
		case strings.HasPrefix(outPath, p+"/"):
			under = strings.TrimPrefix(outPath, p+"/")
		default:
			continue
		}
		if len(p) > best {
			best, root, rel = len(p), r, under
		}
	}
	return root, rel, best >= 0
}

// moduleRoot is the root of the module that holds dir: the nearest
// directory at or above it with a go.mod.
func moduleRoot(dir string) (string, bool) {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d, true
		}
		if filepath.Dir(d) == d {
			return "", false
		}
	}
}

// workspaceModules are the roots of the modules dir's workspace uses: the
// go.work that GOWORK names, or else the nearest at or above dir, as the go
// command finds it; none under GOWORK=off.
func workspaceModules(dir string) []string {
	work := os.Getenv("GOWORK")
	switch work {
	case "off":
		return nil
	case "":
		for d := dir; ; d = filepath.Dir(d) {
			if _, err := os.Stat(filepath.Join(d, "go.work")); err == nil {
				work = filepath.Join(d, "go.work")
				break
			}
			if filepath.Dir(d) == d {
				return nil
			}
		}
	}
	src, err := os.ReadFile(work)
	if err != nil {
		return nil
	}
	var roots []string
	for _, u := range workUses(src) {
		if !filepath.IsAbs(u) {
			u = filepath.Join(filepath.Dir(work), filepath.FromSlash(u))
		}
		roots = append(roots, u)
	}
	return roots
}

// workUses are the directories a go.work's use directives name, as
// written, or none when it does not parse.
func workUses(src []byte) []string {
	f, err := modfile.ParseWork("go.work", src, nil)
	if err != nil {
		return nil
	}
	uses := make([]string, 0, len(f.Use))
	for _, u := range f.Use {
		uses = append(uses, u.Path)
	}
	return uses
}

// bindsGQLGenx reports whether a gqlgen configuration names gqlgenx's
// package, or a name in it, outside a comment: a model, an autobind entry
// or a resolver's package.
func bindsGQLGenx(src []byte) bool {
	sc := bufio.NewScanner(bytes.NewReader(src))
	sc.Buffer(nil, len(src)+1)
	for sc.Scan() {
		line := sc.Text()
		if i := strings.Index(line, "#"); i >= 0 && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t') {
			line = line[:i]
		}
		for rest := line; ; {
			i := strings.Index(rest, gqlgenxPath)
			if i < 0 {
				break
			}
			rest = rest[i+len(gqlgenxPath):]
			if rest == "" || rest[0] != '/' && !isIdent(rest[0]) {
				return true
			}
		}
	}
	return false
}

// isIdent reports whether c may continue an import path's last element.
func isIdent(c byte) bool {
	return c == '_' || c == '-' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// modulePath is the path a go.mod's module directive names, or "".
func modulePath(src []byte) string { return modfile.ModulePath(src) }
