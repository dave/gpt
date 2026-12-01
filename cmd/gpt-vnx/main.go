// Command gpt-vnx builds the Greater Patagonian Trail as a VNX file from
// GPT Master.kmz:
//
//	go run github.com/dave/gpt/cmd/gpt-vnx@<version> -input "GPT Master.kmz" -out out
//
// Heights come from SRTM, cached under ~/.gpt-cache-YYYY-MM/elevations like
// the gpt tool's own.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/dave/gpt/vnxbuild"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "gpt-vnx:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("gpt-vnx", flag.ContinueOnError)
	input := fs.String("input", "GPT Master.kmz", "the GPT master KMZ")
	out := fs.String("out", "out", "the output directory")
	cache := fs.String("cache", "", "the cache directory (default ~/.gpt-cache-YYYY-MM)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments %q", fs.Args())
	}
	dir := *cache
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("finding the home directory for the cache: %w", err)
		}
		now := time.Now()
		dir = filepath.Join(home, fmt.Sprintf(".gpt-cache-%04d-%02d", now.Year(), now.Month()))
	}
	eleDir := filepath.Join(dir, "elevations")
	if err := os.MkdirAll(eleDir, 0o777); err != nil {
		return err
	}
	h, err := vnxbuild.NewSRTM(eleDir)
	if err != nil {
		return err
	}
	doc, st, err := vnxbuild.Build(context.Background(), vnxbuild.Options{Input: *input, Heights: h, Rulings: vnxbuild.GPTRulings()})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*out, 0o777); err != nil {
		return err
	}
	path := filepath.Join(*out, "gpt.vnx")
	if err := vnxbuild.Write(path, doc); err != nil {
		return err
	}
	fmt.Printf("%s: %s sha-256 %s; %d networks, %d nodes, %d arcs (%d cut), %d cross-section joins (%d cuts)\n",
		path, st.Source, st.SHA256, st.Networks, st.Nodes, st.Arcs, st.SplitArcs, st.Joins.Cross, st.Joins.Cuts)
	fmt.Printf("highlights: %v\n", st.Highlights)
	for _, s := range st.AltSplit {
		fmt.Println("  in pieces:", s)
	}
	return nil
}
