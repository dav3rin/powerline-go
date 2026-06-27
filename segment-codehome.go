package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	pwl "github.com/justjanne/powerline-go/powerline"
)

// ---------------------------------------------------------------------------
// codehome segment — a drop-in replacement for the `git` module.
//
// When the checkout is codehome-managed (it carries `refs/codehome/<world>`
// refs) this renders a DISTINCT segment: a codehome glyph, the world name, the
// position vs. the synced trunk (↑ahead / ↓behind / clean) and the same dirty
// counts the git segment shows. Otherwise it delegates to segmentGit so it is
// a faithful stand-in for `git`.
//
// Detection is FAST + LOCAL-ONLY: it only ever shells out to plumbing git
// (`for-each-ref`, `rev-list`, `status --porcelain`). It NEVER touches the
// network, Aurora/S3, or the `codehome` binary — it must render every prompt
// instantly.
//
// ---- knobs you can customize ----------------------------------------------
// Swap the glyph or the colors here. Colors are xterm-256 codes (same space as
// the powerline-go themes). Git uses a branch glyph + pink/green Repo* colors;
// these are deliberately teal so the two never look alike.
var (
	codehomeGlyph      = "◈"          // ◈ diamond mark; try "❖" ❖ or ""
	codehomeFg    uint8 = 15               // white text
	codehomeBg    uint8 = 30               // dark teal background (git clean=148 green, dirty=161 pink)
	codehomeAheadSym   = "↑"          // ↑
	codehomeBehindSym  = "↓"          // ↓
	codehomeCleanSym   = "≡"          // ≡ in sync with trunk
	codehomeDefaultWorld = "dav"           // shown if a world can't be otherwise chosen
	codehomeRefPrefix  = "refs/codehome/"
)

// codehomeWorlds returns the world names carried by refs/codehome/<world>.
// Empty (and no error) means "not codehome-managed" — including outside a repo.
func codehomeWorlds() []string {
	out, err := runGitCommand("git", "--no-optional-locks", "for-each-ref",
		"--format=%(refname)", codehomeRefPrefix)
	if err != nil {
		return nil
	}
	worlds := []string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.HasPrefix(line, codehomeRefPrefix) {
			continue
		}
		// refs/codehome/<world> — take the first path component after the prefix.
		rest := strings.TrimPrefix(line, codehomeRefPrefix)
		world := strings.SplitN(rest, "/", 2)[0]
		if world != "" {
			worlds = append(worlds, world)
		}
	}
	return worlds
}

// codehomePosition returns (ahead, behind) of HEAD relative to the world ref.
func codehomePosition(world string) (ahead int, behind int) {
	ref := codehomeRefPrefix + world
	if out, err := runGitCommand("git", "--no-optional-locks", "rev-list", "--count", ref+"..HEAD"); err == nil {
		ahead, _ = strconv.Atoi(strings.TrimSpace(out))
	}
	if out, err := runGitCommand("git", "--no-optional-locks", "rev-list", "--count", "HEAD.."+ref); err == nil {
		behind, _ = strconv.Atoi(strings.TrimSpace(out))
	}
	return
}

// pickCodehomeWorld chooses the world to display: the one HEAD is closest to
// (smallest ahead+behind distance), breaking ties toward the default world,
// then lexically. With a single world (the common case) it's just that world.
func pickCodehomeWorld(worlds []string) (string, int, int) {
	sort.Strings(worlds)
	bestWorld := ""
	bestAhead, bestBehind := 0, 0
	bestDist := -1
	for _, w := range worlds {
		a, b := codehomePosition(w)
		dist := a + b
		better := bestDist == -1 || dist < bestDist ||
			(dist == bestDist && w == codehomeDefaultWorld)
		if better {
			bestWorld, bestAhead, bestBehind, bestDist = w, a, b, dist
		}
	}
	return bestWorld, bestAhead, bestBehind
}

// codehomeStats parses the same `git status --porcelain` the git segment uses,
// so the dirty counts render identically.
func codehomeStats() repoStats {
	out, err := runGitCommand("git", "--no-optional-locks", "status",
		"--porcelain", "-b", "--ignore-submodules")
	if err != nil {
		return repoStats{}
	}
	return parseGitStats(strings.Split(out, "\n"))
}

func segmentCodehome(p *powerline) []pwl.Segment {
	worlds := codehomeWorlds()
	if len(worlds) == 0 {
		// Not codehome-managed — be a faithful drop-in for `git`.
		return segmentGit(p)
	}

	world, ahead, behind := pickCodehomeWorld(worlds)
	if world == "" {
		world = codehomeDefaultWorld
	}

	// Position vs. the synced trunk.
	var pos string
	switch {
	case ahead > 0 && behind > 0:
		pos = fmt.Sprintf(" %s%d%s%d", codehomeAheadSym, ahead, codehomeBehindSym, behind)
	case ahead > 0:
		pos = fmt.Sprintf(" %s%d", codehomeAheadSym, ahead)
	case behind > 0:
		pos = fmt.Sprintf(" %s%d", codehomeBehindSym, behind)
	default:
		pos = " " + codehomeCleanSym
	}

	content := fmt.Sprintf("%s %s%s", codehomeGlyph, world, pos)

	segments := []pwl.Segment{{
		Name:       "codehome",
		Content:    content,
		Foreground: codehomeFg,
		Background: codehomeBg,
	}}

	// Reuse the git segment's dirty-count rendering so the stat sub-segments
	// (staged / not-staged / untracked / conflicted / stashed) look identical.
	stats := codehomeStats()
	if stashOut, err := runGitCommand("git", "--no-optional-locks", "rev-list", "-g", "refs/stash"); err == nil {
		stats.stashed = strings.Count(stashOut, "\n")
	}
	// ahead/behind already shown above; don't double-render them as stats.
	stats.ahead = 0
	stats.behind = 0
	segments = append(segments, stats.GitSegments(p)...)

	return segments
}
