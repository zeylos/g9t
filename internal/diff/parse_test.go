package diff

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseRaw(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want File
	}{
		{
			name: "empty input",
			raw:  "",
			want: File{},
		},
		{
			name: "modified",
			raw: `diff --git a/p b/p
index 1111111..2222222 100644
--- a/p
+++ b/p
@@ -1,3 +1,3 @@
 one
-two
+TWO
 three
`,
			want: File{Path: "p", Status: 'M',
				Lines: []Line{ctx(1, 1, "one"), rem(2, "two"), add(2, "TWO"), ctx(3, 3, "three")},
				Hunks: []Hunk{{1, 3}}},
		},
		{
			name: "content that looks like headers",
			raw: `diff --git a/p b/p
index 1111111..2222222 100644
--- a/p
+++ b/p
@@ -1,3 +1,4 @@
 @@ -1 +1 @@
-diff --git a/x b/x
+diff --git a/y b/y
+@@ -9 +9 @@
 --- a/p
`,
			want: File{Path: "p", Status: 'M',
				Lines: []Line{ctx(1, 1, "@@ -1 +1 @@"), rem(2, "diff --git a/x b/x"), add(2, "diff --git a/y b/y"), add(3, "@@ -9 +9 @@"), ctx(3, 4, "--- a/p")},
				Hunks: []Hunk{{1, 4}}},
		},
		{
			name: "new file",
			raw: `diff --git a/n b/n
new file mode 100644
index 0000000..2222222
--- /dev/null
+++ b/n
@@ -0,0 +1,2 @@
+a
+b
`,
			want: File{Path: "n", Status: 'A', Lines: []Line{add(1, "a"), add(2, "b")}, Hunks: []Hunk{{0, 2}}},
		},
		{
			name: "deleted file",
			raw: `diff --git a/d b/d
deleted file mode 100644
index 1111111..0000000
--- a/d
+++ /dev/null
@@ -1,2 +0,0 @@
-a
-b
`,
			want: File{Path: "d", Status: 'D', Lines: []Line{rem(1, "a"), rem(2, "b")}, Hunks: []Hunk{{0, 2}}},
		},
		{
			name: "rename with changes",
			raw: `diff --git a/old b/new
similarity index 88%
rename from old
rename to new
index 1111111..2222222 100644
--- a/old
+++ b/new
@@ -1,2 +1,2 @@
 a
-b
+c
`,
			want: File{Path: "new", OldPath: "old", Status: 'R',
				Lines: []Line{ctx(1, 1, "a"), rem(2, "b"), add(2, "c")}, Hunks: []Hunk{{1, 3}}},
		},
		{
			name: "pure rename",
			raw: `diff --git a/old b/new
similarity index 100%
rename from old
rename to new
`,
			want: File{Path: "new", OldPath: "old", Status: 'R'},
		},
		{
			name: "mode change only",
			raw: `diff --git a/m.sh b/m.sh
old mode 100644
new mode 100755
`,
			want: File{Path: "m.sh", Status: 'M', OldMode: "100644", NewMode: "100755"},
		},
		{
			name: "binary",
			raw: `diff --git a/p.bin b/p.bin
index 1111111..2222222 100644
Binary files a/p.bin and b/p.bin differ
`,
			want: File{Path: "p.bin", Status: 'M', Binary: true},
		},
		{
			name: "binary new file",
			raw: `diff --git a/p.bin b/p.bin
new file mode 100644
index 0000000..2222222
Binary files /dev/null and b/p.bin differ
`,
			want: File{Path: "p.bin", Status: 'A', Binary: true},
		},
		{
			name: "no newline on both sides",
			raw: `diff --git a/p b/p
index 1111111..2222222 100644
--- a/p
+++ b/p
@@ -1,2 +1,2 @@
-a
+A
 b
\ No newline at end of file
`,
			want: File{Path: "p", Status: 'M',
				Lines: []Line{rem(1, "a"), add(1, "A"), noEOL(ctx(2, 2, "b"))}, Hunks: []Hunk{{0, 2}}},
		},
		{
			name: "no newline on one side",
			raw: `diff --git a/p b/p
index 1111111..2222222 100644
--- a/p
+++ b/p
@@ -1,2 +1,2 @@
 a
-b
\ No newline at end of file
+b
`,
			want: File{Path: "p", Status: 'M',
				Lines: []Line{ctx(1, 1, "a"), noEOL(rem(2, "b")), add(2, "b")}, Hunks: []Hunk{{1, 3}}},
		},
		{
			name: "CRLF content",
			raw:  "diff --git a/p b/p\nindex 1111111..2222222 100644\n--- a/p\n+++ b/p\n@@ -1,2 +1,2 @@\n a\r\n-b\r\n+c\r\n",
			want: File{Path: "p", Status: 'M',
				Lines: []Line{cr(ctx(1, 1, "a")), cr(rem(2, "b")), cr(add(2, "c"))}, Hunks: []Hunk{{1, 3}}},
		},
		{
			name: "path with a space",
			raw:  "diff --git a/a b.txt b/a b.txt\nindex 1111111..2222222 100644\n--- a/a b.txt\t\n+++ b/a b.txt\t\n@@ -1 +1 @@\n-x\n+y\n",
			want: File{Path: "a b.txt", Status: 'M', Lines: []Line{rem(1, "x"), add(1, "y")}, Hunks: []Hunk{{0, 2}}},
		},
		{
			name: "quoted path",
			raw: `diff --git "a/ta\tb\"c\\d.txt" "b/ta\tb\"c\\d.txt"
index 1111111..2222222 100644
--- "a/ta\tb\"c\\d.txt"
+++ "b/ta\tb\"c\\d.txt"
@@ -1 +1 @@
-x
+y
`,
			want: File{Path: "ta\tb\"c\\d.txt", Status: 'M', Lines: []Line{rem(1, "x"), add(1, "y")}, Hunks: []Hunk{{0, 2}}},
		},
		{
			name: "quoted rename paths",
			raw: `diff --git "a/ta\tb" "b/q\\d.txt"
similarity index 50%
rename from "ta\tb"
rename to "q\\d.txt"
`,
			want: File{Path: `q\d.txt`, OldPath: "ta\tb", Status: 'R'},
		},
		{
			name: "quoted path without hunk",
			raw: `diff --git "a/ta\tb" "b/ta\tb"
old mode 100644
new mode 100755
`,
			want: File{Path: "ta\tb", Status: 'M', OldMode: "100644", NewMode: "100755"},
		},
		{
			name: "empty new file",
			raw: `diff --git a/e b/e
new file mode 100644
index 0000000..e69de29
`,
			want: File{Path: "e", Status: 'A'},
		},
		{
			name: "type change",
			raw: `diff --git a/f b/f
deleted file mode 100644
index 45b983b..0000000
--- a/f
+++ /dev/null
@@ -1 +0,0 @@
-hi
diff --git a/f b/f
new file mode 120000
index 0000000..1de5659
--- /dev/null
+++ b/f
@@ -0,0 +1 @@
+target
\ No newline at end of file
`,
			want: File{Path: "f", Status: 'T', Lines: []Line{noEOL(add(1, "target"))}, Hunks: []Hunk{{0, 1}}},
		},
		{
			name: "hunk without count",
			raw:  "diff --git a/p b/p\nindex 1111111..2222222 100644\n--- a/p\n+++ b/p\n@@ -1 +1 @@\n-x\n+y\n",
			want: File{Path: "p", Status: 'M', Lines: []Line{rem(1, "x"), add(1, "y")}, Hunks: []Hunk{{0, 2}}},
		},
		{
			name: "several hunks give gaps",
			raw: `diff --git a/p b/p
index 1111111..2222222 100644
--- a/p
+++ b/p
@@ -3,3 +3,3 @@ func a() {
 c3
-c4
+C4
 c5
@@ -20,4 +20,5 @@ func b() {
 c20
 c21
+new
 c22
 c23
@@ -30,2 +31,2 @@
-x
+y
 z
`,
			want: File{Path: "p", Status: 'M', Partial: true,
				Lines: []Line{
					{Kind: Gap, Text: "@@ -3,3 +3,3 @@ func a() {"},
					ctx(3, 3, "c3"), rem(4, "c4"), add(4, "C4"), ctx(5, 5, "c5"),
					{Kind: Gap, Text: "@@ -20,4 +20,5 @@ func b() {"},
					ctx(20, 20, "c20"), ctx(21, 21, "c21"), add(22, "new"), ctx(22, 23, "c22"), ctx(23, 24, "c23"),
					{Kind: Gap, Text: "@@ -30,2 +31,2 @@"},
					rem(30, "x"), add(31, "y"), ctx(31, 32, "z"),
				},
				Hunks: []Hunk{{2, 4}, {8, 9}, {12, 14}}},
		},
		{
			name: "first hunk at line 1 and a continuing hunk give no gap",
			raw: `diff --git a/p b/p
index 1111111..2222222 100644
--- a/p
+++ b/p
@@ -1,2 +1,2 @@
-a
+A
 b
@@ -3,2 +3,2 @@
 c
-d
+D
`,
			want: File{Path: "p", Status: 'M',
				Lines: []Line{rem(1, "a"), add(1, "A"), ctx(2, 2, "b"), ctx(3, 3, "c"), rem(4, "d"), add(4, "D")},
				Hunks: []Hunk{{0, 2}, {4, 6}}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse([]byte(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			got.OldBlob, got.NewBlob = "", "" // TestParseBlobIds covers the ids
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	tests := map[string]string{
		"no header":      "@@ -1 +1 @@\n-a\n+b\n",
		"short hunk":     "diff --git a/p b/p\n--- a/p\n+++ b/p\n@@ -1,3 +1,3 @@\n a\n",
		"missing plus":   "diff --git a/p b/p\n--- a/p\n",
		"bad hunk lines": "diff --git a/p b/p\n--- a/p\n+++ b/p\n@@ -1 +1 @@\n?x\n",
		"too many lines": "diff --git a/p b/p\n--- a/p\n+++ b/p\n@@ -1 +1 @@\n-a\n-b\n+c\n",
	}
	for name, raw := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(raw)); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestParseKeepsInnerCarriageReturn(t *testing.T) {
	f := mustParse(t, []byte("diff --git a/p b/p\n--- a/p\n+++ b/p\n@@ -1 +1 @@\n-a\rb\r\r\n+c\n"))
	if got := f.Lines[0].Text; got != "a\rb\r" {
		t.Errorf("got %q", got)
	}
	if !strings.HasPrefix(f.Path, "p") {
		t.Errorf("path %q", f.Path)
	}
}
