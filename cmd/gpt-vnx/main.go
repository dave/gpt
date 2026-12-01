// Command gpt-vnx builds the Greater Patagonian Trail as a VNX file from
// GPT Master.kmz:
//
//	go run github.com/dave/gpt/cmd/gpt-vnx@<version> -input "GPT Master.kmz" -out out
//
// Heights come from the Terrain Tiles on AWS (Terrarium), cached under
// ~/.gpt-cache-YYYY-MM/terrarium.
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
	cache := fs.String("cache", "", "the trail notes readings cache (default ~/.gpt-cache-YYYY-MM/notes-analysis)")
	notes := fs.Bool("notes", true, "build the trail notes from the wiki snapshot")
	manifest := fs.String("wiki-snapshot", "", "the wiki snapshot manifest (default wiki-snapshot.json next to the KMZ)")
	refresh := fs.Bool("wiki-refresh", false, "download the wiki pages into a new snapshot next to the KMZ, write the manifest, and stop")
	analyse := fs.Bool("analyse", true, "read the trail notes units with no cached reading through the AI provider")
	reanalyse := fs.Bool("reanalyse", false, "read every trail notes unit again")
	ai := aiFlag(fs)
	aiModel := fs.String("ai-model", vnxbuild.DefaultModel, "the model the readings use")
	photos := fs.Bool("photos", false, "fetch each section's Wikiexplora photos and write gpt.vnz with them")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments %q", fs.Args())
	}
	mf := *manifest
	if mf == "" {
		mf = filepath.Join(filepath.Dir(*input), vnxbuild.WikiSnapshotFile)
	}
	if *refresh {
		return vnxbuild.RefreshWiki(*input, mf, time.Now().Format("2006-01-02"))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("finding the home directory for the caches: %w", err)
	}
	now := time.Now()
	gptCache := filepath.Join(home, fmt.Sprintf(".gpt-cache-%04d-%02d", now.Year(), now.Month()))
	terrainDir := filepath.Join(gptCache, "terrarium")
	if *photos && !*notes {
		return fmt.Errorf("-photos needs -notes: a section's photos are found by its note's Wikiexplora link")
	}
	h, _, err := vnxbuild.NewTerrarium(vnxbuild.TerrariumURL, terrainDir)
	if err != nil {
		return err
	}
	o := vnxbuild.Options{Input: *input, Heights: h, Rulings: vnxbuild.GPTRulings()}
	if *notes {
		a := vnxbuild.AnalyseOptions{Analyse: *analyse, Reanalyse: *reanalyse, CacheDir: *cache, Log: os.Stdout}
		if a.CacheDir == "" {
			a.CacheDir = filepath.Join(gptCache, "notes-analysis")
		}
		// The provider (and its key) is checked when there is a unit to
		// read, before the first call.
		a.Open = func() (vnxbuild.Provider, error) { return vnxbuild.NewProvider(*ai, *aiModel) }
		o.Notes = &vnxbuild.NotesOptions{Manifest: mf, Analyse: a}
	}
	doc, st, err := vnxbuild.Build(context.Background(), o)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*out, 0o777); err != nil {
		return err
	}
	path := filepath.Join(*out, "gpt.vnx")
	if *photos {
		path = filepath.Join(*out, "gpt.vnz")
		rep, err := vnxbuild.WriteWithPhotos(path, doc, filepath.Join(gptCache, "wiki-photos"))
		if err != nil {
			return err
		}
		fmt.Printf("photos: %d files on %d sections (%d refs), %d bytes\n", rep.Photos, rep.Sections, rep.Refs, rep.Bytes)
	} else if err := vnxbuild.Write(path, doc); err != nil {
		return err
	}
	fmt.Printf("%s: %s sha-256 %s; %d networks, %d nodes, %d arcs (%d cut), %d cross-section joins (%d cuts)\n",
		path, st.Source, st.SHA256, st.Networks, st.Nodes, st.Arcs, st.SplitArcs, st.Joins.Cross, st.Joins.Cuts)
	fmt.Printf("highlights: %v\n", st.Highlights)
	for _, s := range st.AltSplit {
		fmt.Println("  in pieces:", s)
	}
	// Placement errors are reported, not fatal.
	for _, e := range st.PlaceErrors {
		fmt.Println("  placement:", e)
	}
	if *notes {
		fmt.Printf("trail notes: %s; placed %v; %d placement errors\n", st.TrailNotes, st.Notes, len(st.PlaceErrors))
	}
	return nil
}

// aiFlag is -ai: the claude CLI by default; the Anthropic API only when asked
// for.
func aiFlag(fs *flag.FlagSet) *string {
	return fs.String("ai", "claude-code", "the AI provider: claude-code (the claude CLI, on your Claude plan) or anthropic (the API, ANTHROPIC_API_KEY)")
}
