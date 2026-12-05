package main

import (
	"bytes"
	"flag"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

type section struct{ ID, Text string }

type page struct {
	Root, Title, Description string
	Guide                    template.HTML
	Sections                 []section
}

func main() {
	out := flag.String("out", "site/dist", "output directory (use an empty directory for custom output)")
	flag.Parse()
	if err := build(".", *out); err != nil {
		log.Fatal(err)
	}
}

func build(root, out string) error {
	guide, err := os.ReadFile(filepath.Join(root, "docs/setup.md"))
	if err != nil {
		return err
	}
	setup := page{Root: "../", Title: "Set up Edition | Edition", Description: "Install Edition and add your first feed."}
	md := goldmark.New(goldmark.WithParserOptions(parser.WithAutoHeadingID()))
	doc := md.Parser().Parse(text.NewReader(guide))
	err = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if h, ok := n.(*ast.Heading); entering && ok && h.Level == 2 {
			id, _ := h.AttributeString("id")
			setup.Sections = append(setup.Sections, section{string(id.([]byte)), string(h.Text(guide))})
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return err
	}
	var rendered bytes.Buffer
	if err := md.Renderer().Render(&rendered, guide, doc); err != nil {
		return err
	}
	// Goldmark's safe renderer omits raw HTML and filters dangerous link destinations.
	setup.Guide = template.HTML(rendered.String())

	// Only the repository's generated directory is disposable. Never clear an
	// arbitrary directory supplied on the command line.
	root, err = filepath.Abs(root)
	if err != nil {
		return err
	}
	out, err = filepath.Abs(out)
	if err != nil {
		return err
	}
	static := filepath.Join(root, "site/static")
	if rel, err := filepath.Rel(static, out); err == nil && filepath.IsLocal(rel) {
		return fmt.Errorf("output directory %s is inside public assets", out)
	}
	if out == filepath.Join(root, "site/dist") {
		if err := os.RemoveAll(out); err != nil {
			return err
		}
	} else if entries, err := os.ReadDir(out); err != nil && !os.IsNotExist(err) {
		return err
	} else if len(entries) != 0 {
		return fmt.Errorf("output directory %s is not empty", out)
	}

	write := func(name string, data []byte) error {
		path := filepath.Join(out, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		return os.WriteFile(path, data, 0644)
	}
	copyFile := func(src, dest string) error {
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		return write(dest, data)
	}
	for _, p := range []struct {
		child, path string
		data        page
	}{
		{"home.html", "index.html", page{Root: "./", Title: "Edition | Calm briefings from your RSS feeds", Description: "A self-hosted RSS reader that groups overlapping posts into cited briefings, builds a dated front page, and stays fast online and offline."}},
		{"setup.html", "setup/index.html", setup},
	} {
		templates := filepath.Join(root, "site/templates")
		t, err := template.ParseFiles(filepath.Join(templates, "layout.html"), filepath.Join(templates, p.child))
		if err != nil {
			return err
		}
		var html bytes.Buffer
		if err := t.ExecuteTemplate(&html, "layout", p.data); err != nil {
			return err
		}
		if err := write(p.path, html.Bytes()); err != nil {
			return err
		}
	}
	if err := write("docs/setup.md", guide); err != nil {
		return err
	}
	if err := copyFile(filepath.Join(root, "llms.txt"), "llms.txt"); err != nil {
		return err
	}
	for _, name := range []string{"edition-front-page.png", "edition-desktop.png", "edition-mobile.png", "edition-manage-feeds.png", "edition-custom-topics.png", "edition-reader-open.png", "edition-saved.png"} {
		if err := copyFile(filepath.Join(root, "docs/media", name), filepath.Join("media", name)); err != nil {
			return err
		}
	}
	return filepath.WalkDir(static, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("not a regular public asset: %s", path)
		}
		name, err := filepath.Rel(static, path)
		if err != nil {
			return err
		}
		return copyFile(path, filepath.Join("assets", name))
	})
}
