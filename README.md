# gpt

Manipulates the route files for the Greater Patagonia Trail.

## Install

### Mac / Linux

Use [homebrew](https://brew.sh/) to install:

```
brew install dave/gpt/gpt
```

to upgrade: 

```
brew upgrade dave/gpt/gpt
```

### Windows

Download the binary from the [releases page](https://github.com/dave/gpt/releases).


## Usage

Create an empty directory, and copy `GPT Master.kmz` into it. This file is included in [the track files zip](https://www.wikiexplora.com/Greater_Patagonian_Trail#The_GPT_Track_Files).

Run the `gpt` command in that directory. 

The command will create a new directory `output` with the output files.
 

```
Usage of gpt:
  -ele
    	lookup elevations (default true)
  -output string
    	output dir (default "./output")
  -points string
    	all points file (default "./All Points.kmz")
  -stamp string
    	date stamp for output files (default "20200403")
  -tracks string
    	all tracks file (default "./All Tracks.kmz")
  -version
    	show version
```

## gpt-vnx: the GPT as a VNX file

`gpt-vnx` builds the whole Greater Patagonian Trail from `GPT Master.kmz` as one
[VNX](https://github.com/dave/vnx) file, `gpt.vnx`:

- one network per section, its lines joined by the vnx merge library, with
  SRTM heights on every point;
- the regular routes, options and variants, terrain, experimental, verification
  and one-way stretches as highlights over the network's arcs;
- the section waypoints, the resupply towns, place names, start and end points
  and important information as points;
- the GPT data types and two rule sets ("GPT lines", "GPT waypoints") that style
  it, and a map key at the top of each section's note;
- the trail notes from each section's Wikiexplora page, grouped into notes and
  placed on the section, its points and its stretches.

### Go version

It needs Go 1.25.6 or later (the vnx library's version). An older Go downloads
the right toolchain by itself (`GOTOOLCHAIN=auto`, the default).

### Running it

From a clone of this repo:

```
go run ./cmd/gpt-vnx -input "GPT Master.kmz" -out out
```

or without a clone, `go run github.com/dave/gpt/cmd/gpt-vnx@<version> ...`.

The first time, download the Wikiexplora pages the notes are read from. This
writes a dated snapshot folder and `wiki-snapshot.json` next to the KMZ, and
stops:

```
go run ./cmd/gpt-vnx -input "GPT Master.kmz" -wiki-refresh
```

### Flags

| Flag | Default | What it does |
|---|---|---|
| `-input` | `GPT Master.kmz` | the GPT master KMZ |
| `-out` | `out` | the output folder: `gpt.vnx`, or `gpt.vnz` with `-photos` |
| `-notes` | `true` | build the trail notes from the wiki snapshot |
| `-wiki-snapshot` | `wiki-snapshot.json` next to the KMZ | the snapshot manifest |
| `-wiki-refresh` | `false` | download the pages into a new snapshot, write the manifest, and stop |
| `-analyse` | `true` | read the note groups that have no cached reading |
| `-reanalyse` | `false` | read every note group again |
| `-ai` | `anthropic` | the AI provider: `anthropic` or `claude-code` |
| `-ai-model` | `claude-opus-5-5` | the model the readings use |
| `-cache` | `~/.gpt-cache-YYYY-MM/notes-analysis` | the cache of note readings |
| `-photos` | `false` | fetch each section's Wikiexplora photos and write `gpt.vnz` |

### Reading the trail notes

Each group of paragraphs on a page (a part, a season, a long log cut at a
report) is read once by an AI model, which says how the paragraphs make notes,
their dates and authors, and the places each is about. The tool checks each
reading (every paragraph in exactly one note, known kinds, real places) and
asks once more if a reading fails. The readings are cached, one file per group,
keyed by a hash of the group's text. The first run reads every group; later
runs read only new or changed ones, so a rebuild with an unchanged snapshot
reads nothing. With `-analyse=false`, a group with no reading stops the build.

Two providers:

- `-ai anthropic`: the Anthropic Messages API, with your key in the
  `ANTHROPIC_API_KEY` environment variable.
- `-ai claude-code`: the `claude` command line tool in print mode, on your
  Claude plan; no API key.

### Caches

Everything the tool downloads or reads is cached under `~/.gpt-cache-YYYY-MM/`
(a new folder each month): `elevations` (SRTM tiles), `notes-analysis` (the
note readings) and `wiki-photos` (pages and photos for `-photos`).

### Photos

With `-photos` (it needs `-notes`), the tool fetches each section page's photos
at build time, prepares them as JPEGs of at most 2560 pixels on the long edge,
and writes `gpt.vnz`: the document with the photos beside it, at most ten per
section.

### Licence

MIT: see [LICENSE](LICENSE).
