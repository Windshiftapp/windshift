package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"log"
	"os"
	"strings"
)

type sourceFile struct {
	Path, Source string
}

type finding struct {
	Path       string
	Start, End int
}

func main() {
	var files []sourceFile
	if err := json.NewDecoder(os.Stdin).Decode(&files); err != nil {
		log.Fatal(err)
	}
	findings := []finding{}
	for _, input := range files {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, input.Path, input.Source, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			log.Fatal(err)
		}
		if ast.IsGenerated(file) {
			continue
		}
		remaining := file.Comments
		ast.Inspect(file, func(node ast.Node) bool {
			var body *ast.BlockStmt
			switch fn := node.(type) {
			case *ast.FuncDecl:
				body = fn.Body
			case *ast.FuncLit:
				body = fn.Body
			default:
				return true
			}
			if body == nil {
				return false
			}
			for len(remaining) > 0 && remaining[0].Pos() < body.End() {
				group := remaining[0]
				remaining = remaining[1:]
				if group.Pos() < body.Pos() {
					continue
				}
				for _, comment := range group.List {
					text := comment.Text
					if strings.HasPrefix(text, "//go:") || strings.HasPrefix(text, "//nolint:") ||
						strings.HasPrefix(text, "// codeql[") || strings.HasPrefix(text, "//codeql[") ||
						strings.HasPrefix(text, "// #nosec ") || strings.HasPrefix(text, "//line ") {
						continue
					}
					findings = append(findings, finding{input.Path, fset.PositionFor(comment.Pos(), false).Line, fset.PositionFor(comment.End(), false).Line})
				}
			}
			return false
		})
	}
	if err := json.NewEncoder(os.Stdout).Encode(findings); err != nil {
		log.Fatal(err)
	}
}
