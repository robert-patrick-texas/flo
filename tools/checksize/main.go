// Checksize stops a Go file of more than 400 lines and a function of more than 60. Generated files are free.
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxFile     = 400
	maxFunction = 60
)

func main() {
	found := 0
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || path == "dist" || path == "web" || (strings.HasPrefix(d.Name(), ".") && path != ".")) {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		n, err := check(path)
		found += n
		return err
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "checksize:", err)
		os.Exit(1)
	}
	if found > 0 {
		os.Exit(1)
	}
}

func check(path string) (found int, err error) {
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, path, nil, parser.ParseComments)
	if err != nil || ast.IsGenerated(file) {
		return 0, err
	}
	if n := set.File(file.Pos()).LineCount(); n > maxFile {
		fmt.Printf("%s has %d lines: cut it at a natural seam, %d at most\n", path, n, maxFile)
		found++
	}
	for _, d := range file.Decls {
		f, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		from, to := set.Position(f.Pos()), set.Position(f.End())
		if n := to.Line - from.Line + 1; n > maxFunction {
			fmt.Printf("%s: %s has %d lines, %d at most\n", from, f.Name.Name, n, maxFunction)
			found++
		}
	}
	return found, nil
}
