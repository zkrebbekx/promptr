// Command promptr compiles .promptr schema files into Go.
//
// Usage:
//
//	promptr generate [path ...]   compile .promptr files (default ".")
//	promptr fmt [-w] [path ...]   canonically format .promptr files
//	promptr version               print version
//
// A path may be a .promptr file, a directory (its *.promptr files), or a
// "dir/..." pattern (recursive). Each foo.promptr is compiled to foo.promptr.go
// in the same directory, in that directory's Go package. Designed to run under
// //go:generate.
package main

import (
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"

	"github.com/zkrebbekx/promptr/codegen"
	"github.com/zkrebbekx/promptr/dsl"
)

var version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "generate":
		os.Exit(cmdGenerate(os.Args[2:]))
	case "check":
		os.Exit(cmdCheck(os.Args[2:]))
	case "fmt":
		os.Exit(cmdFmt(os.Args[2:]))
	case "version", "-v", "--version":
		fmt.Println("promptr", version)
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "promptr: unknown command %q\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `promptr - typed prompt compiler

usage:
  promptr generate [-pkg name] [path ...]   compile .promptr files (default ".")
  promptr check [path ...]                  parse + validate without writing Go
  promptr fmt [-w] [-l] [path ...]          canonically format .promptr files
  promptr version

`)
}

// cmdFmt canonically formats .promptr files. By default it writes the formatted
// source to stdout; -w rewrites files in place, and -l lists files that are not
// already formatted (exit 1 if any are, for CI). A parse error leaves the file
// untouched and is reported.
func cmdFmt(args []string) int {
	fs := flag.NewFlagSet("fmt", flag.ExitOnError)
	write := fs.Bool("w", false, "rewrite files in place instead of writing to stdout")
	list := fs.Bool("l", false, "list files whose formatting differs from promptr fmt")
	_ = fs.Parse(args)
	paths := fs.Args()
	if len(paths) == 0 {
		paths = []string{"."}
	}

	files, err := collect(paths)
	if err != nil {
		fmt.Fprintln(os.Stderr, "promptr:", err)
		return 1
	}
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "promptr: no .promptr files found")
		return 1
	}

	rc := 0
	for _, in := range files {
		srcBytes, rerr := os.ReadFile(filepath.Clean(in))
		if rerr != nil {
			fmt.Fprintf(os.Stderr, "promptr: %s: %v\n", in, rerr)
			rc = 1
			continue
		}
		out, ferr := dsl.Format(string(srcBytes))
		if ferr != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", in, ferr)
			rc = 1
			continue
		}
		changed := out != string(srcBytes)
		switch {
		case *list:
			if changed {
				fmt.Println(in)
				rc = 1
			}
		case *write:
			if changed {
				if werr := writeSource(in, []byte(out)); werr != nil {
					fmt.Fprintf(os.Stderr, "promptr: %s: %v\n", in, werr)
					rc = 1
					continue
				}
				fmt.Println("promptr: formatted", in)
			}
		default:
			fmt.Print(out)
		}
	}
	return rc
}

// cmdCheck parses and semantically validates .promptr files without generating
// Go, reporting syntax errors and resolution/test diagnostics. Exit 1 on any
// problem — suitable for CI and pre-commit.
func cmdCheck(args []string) int {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	_ = fs.Parse(args)
	paths := fs.Args()
	if len(paths) == 0 {
		paths = []string{"."}
	}

	files, err := collect(paths)
	if err != nil {
		fmt.Fprintln(os.Stderr, "promptr:", err)
		return 1
	}
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "promptr: no .promptr files found")
		return 1
	}

	rc := 0
	for _, in := range files {
		srcBytes, rerr := os.ReadFile(filepath.Clean(in))
		if rerr != nil {
			fmt.Fprintf(os.Stderr, "promptr: %s: %v\n", in, rerr)
			rc = 1
			continue
		}
		f, perr := dsl.Parse(string(srcBytes))
		if perr != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", in, perr)
			rc = 1
		}
		diags := dsl.Validate(f)
		for _, d := range diags {
			fmt.Fprintf(os.Stderr, "%s:%d: %s\n", in, d.Line, d.Msg)
		}
		if len(diags) > 0 {
			rc = 1
		}
		if perr == nil && len(diags) == 0 {
			fmt.Println("promptr: ok", in)
		}
	}
	return rc
}

func cmdGenerate(args []string) int {
	fs := flag.NewFlagSet("generate", flag.ExitOnError)
	pkg := fs.String("pkg", "", "override the Go package name (default: inferred)")
	_ = fs.Parse(args)

	paths := fs.Args()
	if len(paths) == 0 {
		paths = []string{"."}
	}

	files, err := collect(paths)
	if err != nil {
		fmt.Fprintln(os.Stderr, "promptr:", err)
		return 1
	}
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "promptr: no .promptr files found")
		return 1
	}

	rc := 0
	for _, in := range files {
		if err := compileFile(in, *pkg); err != nil {
			fmt.Fprintf(os.Stderr, "promptr: %s: %v\n", in, err)
			rc = 1
			continue
		}
		fmt.Println("promptr:", in, "->", outPath(in))
	}
	return rc
}

func compileFile(in, pkgOverride string) error {
	srcBytes, err := os.ReadFile(filepath.Clean(in))
	if err != nil {
		return err
	}
	f, perr := dsl.Parse(string(srcBytes))
	if perr != nil {
		return perr
	}
	pkg := pkgOverride
	if pkg == "" {
		pkg = inferPackage(filepath.Dir(in))
	}
	out, err := codegen.Generate(pkg, f)
	if err != nil {
		return err
	}
	if err := writeSource(outPath(in), out); err != nil {
		return err
	}
	// Emit a sibling _test.go for any `test` blocks; remove a stale one when the
	// file no longer has assertable tests, so toggling tests off stays clean.
	tests, terr := codegen.GenerateTests(pkg, f)
	if terr != nil {
		return terr
	}
	if tests == nil {
		if rerr := os.Remove(testPath(in)); rerr != nil && !os.IsNotExist(rerr) {
			return rerr
		}
		return nil
	}
	return writeSource(testPath(in), tests)
}

func outPath(in string) string {
	return strings.TrimSuffix(in, ".promptr") + ".promptr.go"
}

func testPath(in string) string {
	return strings.TrimSuffix(in, ".promptr") + ".promptr_test.go"
}

// writeSource writes a Go or .promptr source file.
func writeSource(path string, data []byte) error {
	// A source file is read by the user's editor, the go tool and version
	// control, like the other source files of the package, so it is 0644.
	return os.WriteFile(path, data, 0o644) //nolint:gosec // G306: Source files must be readable by the group, see above.
}

// collect resolves the path args to a deduplicated list of .promptr files.
func collect(paths []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, p := range paths {
		var err error
		if root, ok := strings.CutSuffix(p, "..."); ok {
			err = collectTree(root, add)
		} else {
			err = collectPath(p, add)
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// collectTree adds each .promptr file below root. An empty root is ".".
func collectTree(root string, add func(string)) error {
	if root == "" {
		root = "."
	}
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".promptr") {
			add(path)
		}
		return nil
	})
}

// collectPath adds the file p, or each .promptr file directly in the
// directory p.
func collectPath(p string, add func(string)) error {
	info, err := os.Stat(p)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		add(p)
		return nil
	}
	matches, err := filepath.Glob(filepath.Join(p, "*.promptr"))
	if err != nil {
		return err
	}
	for _, m := range matches {
		add(m)
	}
	return nil
}

// inferPackage reads the first Go file in dir for its package clause; failing
// that, it sanitizes the directory's base name into a valid identifier.
func inferPackage(dir string) string {
	if matches, _ := filepath.Glob(filepath.Join(dir, "*.go")); len(matches) > 0 {
		fset := token.NewFileSet()
		for _, m := range matches {
			if strings.HasSuffix(m, ".promptr.go") {
				continue
			}
			af, err := parser.ParseFile(fset, m, nil, parser.PackageClauseOnly)
			if err == nil && af.Name != nil {
				return af.Name.Name
			}
		}
	}
	return sanitizeIdent(filepath.Base(dir))
}

func sanitizeIdent(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c == '_':
			b.WriteByte(c)
		case c >= '0' && c <= '9':
			if b.Len() == 0 {
				b.WriteByte('_')
			}
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return "main"
	}
	return strings.ToLower(b.String())
}
