package git

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const fieldSep = "\x1f"

func parseUnix(s string) time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// records splits NUL-terminated fields into records of n fields. git can add a newline after a record.
func records(b []byte, n int) ([][]string, error) {
	toks := strings.Split(string(b), "\x00")
	if last := len(toks) - 1; strings.Trim(toks[last], "\n") == "" {
		toks = toks[:last]
	}
	if len(toks)%n != 0 {
		return nil, fmt.Errorf("git: %d fields do not fit records of %d", len(toks), n)
	}
	var out [][]string
	for i := 0; i < len(toks); i += n {
		rec := toks[i : i+n]
		rec[0] = strings.TrimLeft(rec[0], "\n")
		out = append(out, rec)
	}
	return out, nil
}

func parseStatus(b []byte) ([]StatusEntry, error) {
	var entries []StatusEntry
	recs := bytes.Split(b, []byte{0})
	for i := 0; i < len(recs); i++ {
		rec := string(recs[i])
		if rec == "" {
			continue
		}
		switch rec[0] {
		case '1', '2', 'u':
			n := map[byte]int{'1': 9, '2': 10, 'u': 11}[rec[0]]
			f := strings.SplitN(rec, " ", n)
			if len(f) != n || len(f[1]) != 2 {
				return nil, fmt.Errorf("git status: bad entry %q", rec)
			}
			e := StatusEntry{Path: f[n-1], X: f[1][0], Y: f[1][1], Unmerged: rec[0] == 'u'}
			if rec[0] == '2' {
				i++
				if i >= len(recs) || len(recs[i]) == 0 {
					return nil, fmt.Errorf("git status: missing original path for %q", rec)
				}
				e.OldPath = string(recs[i])
			}
			entries = append(entries, e)
		case '?':
			if len(rec) < 3 {
				return nil, fmt.Errorf("git status: bad entry %q", rec)
			}
			entries = append(entries, StatusEntry{Path: rec[2:], X: '?', Y: '?', Untracked: true})
		}
	}
	return entries, nil
}

func parseNameStatus(b []byte) ([]FileChange, error) {
	var files []FileChange
	recs := strings.Split(string(b), "\x00")
	for i := 0; i < len(recs); i++ {
		code := recs[i]
		if code == "" {
			continue
		}
		fc := FileChange{Status: code[0]}
		if code[0] == 'R' || code[0] == 'C' {
			if i+2 >= len(recs) || recs[i+1] == "" || recs[i+2] == "" {
				return nil, fmt.Errorf("git diff: truncated name-status output")
			}
			fc.OldPath, fc.Path = recs[i+1], recs[i+2]
			i += 2
		} else {
			if i+1 >= len(recs) || recs[i+1] == "" {
				return nil, fmt.Errorf("git diff: truncated name-status output")
			}
			fc.Path = recs[i+1]
			i++
		}
		files = append(files, fc)
	}
	return files, nil
}

const branchFormat = "%(refname)%00%(objectname)%00%(objectname:short)%00%(upstream:short)%00%(committerdate:unix)%00%(HEAD)%00%(symref)%00%(contents:subject)%00"

// parseBranches returns the current branch first, then local branches, then remote branches. Each group keeps the input order.
func parseBranches(b []byte) ([]Branch, error) {
	var current, local, remote []Branch
	recs, err := records(b, 8)
	if err != nil {
		return nil, err
	}
	for _, f := range recs {
		if f[6] != "" {
			continue
		}
		br := Branch{Ref: f[0], Hash: f[1], Short: f[2], Upstream: f[3], Time: parseUnix(f[4]), Current: f[5] == "*", Subject: f[7]}
		switch {
		case strings.HasPrefix(f[0], "refs/heads/"):
			br.Name = strings.TrimPrefix(f[0], "refs/heads/")
		case strings.HasPrefix(f[0], "refs/remotes/"):
			br.Name = strings.TrimPrefix(f[0], "refs/remotes/")
			br.Remote = true
		default:
			continue
		}
		switch {
		case br.Current:
			current = append(current, br)
		case br.Remote:
			remote = append(remote, br)
		default:
			local = append(local, br)
		}
	}
	return append(append(current, local...), remote...), nil
}

const tagFormat = "%(refname)%00%(objecttype)%00%(objectname)%00%(objectname:short)%00%(*objecttype)%00%(*objectname)%00%(*objectname:short)%00%(creatordate:unix)%00%(contents:subject)%00"

func parseTags(b []byte) ([]Tag, error) {
	var tags []Tag
	recs, err := records(b, 9)
	if err != nil {
		return nil, err
	}
	for _, f := range recs {
		t := Tag{Name: strings.TrimPrefix(f[0], "refs/tags/"), Ref: f[0], Object: f[2], Time: parseUnix(f[7]), Subject: f[8]}
		switch {
		case f[1] == "commit":
			t.Hash, t.Short = f[2], f[3]
		case f[1] == "tag" && f[4] == "commit":
			t.Hash, t.Short, t.Annotated = f[5], f[6], true
		default:
			continue
		}
		tags = append(tags, t)
	}
	return tags, nil
}

const commitFormat = "%H%x00%h%x00%an%x00%ct%x00%P%x00%s"

func parseCommits(b []byte) ([]Commit, error) {
	var commits []Commit
	recs, err := records(b, 6)
	if err != nil {
		return nil, err
	}
	for _, f := range recs {
		c := Commit{Hash: f[0], Short: f[1], Author: f[2], Time: parseUnix(f[3]), Subject: f[5]}
		if f[4] != "" {
			c.Parents = strings.Fields(f[4])
		}
		commits = append(commits, c)
	}
	return commits, nil
}

const stashFormat = "%gd%x00%H%x00%ct%x00%gs"

func parseStashes(b []byte) ([]Stash, error) {
	var stashes []Stash
	recs, err := records(b, 4)
	if err != nil {
		return nil, err
	}
	for _, f := range recs {
		s := Stash{Name: f[0], Hash: f[1], Time: parseUnix(f[2]), Subject: f[3]}
		rest, ok := strings.CutPrefix(f[3], "WIP on ")
		if !ok {
			rest, ok = strings.CutPrefix(f[3], "On ")
		}
		if ok {
			s.Branch, _, _ = strings.Cut(rest, ":")
		}
		stashes = append(stashes, s)
	}
	return stashes, nil
}
