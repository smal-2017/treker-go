package xlsxio

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"treker-go/internal/domain"
)

func TestToFloat(t *testing.T) {
	cases := []struct {
		in   any
		want float64
		ok   bool
	}{
		{"1.5E-3", 0.0015, true},
		{"5,18", 5.18, true},
		{"51.8N", 51.8, true},
		{"32.7W", -32.7, true},
		{"точка 1", 0, false},
		{"12.5.6", 0, false},
		{"—", 0, false},
		{"N/A", 0, false},
		{true, 0, false},
		{math.NaN(), 0, false},
		{math.Inf(1), 0, false},
		{182, 182, true},
		{138.42, 138.42, true},
	}
	for _, c := range cases {
		got, ok := ToFloat(c.in)
		if ok != c.ok || (ok && math.Abs(got-c.want) > 1e-12) {
			t.Errorf("ToFloat(%#v) = %v %v, want %v %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestHeadersAndGuess(t *testing.T) {
	english := [][]any{{"name", "longitude", "latitude", "note"}, {1, 37.6, 55.7, "a"}}
	idx := FindHeaderRow(english)
	if idx != 0 {
		t.Fatal(idx)
	}
	lat, lon, comment, start, amb := PickColumns(english, idx)
	if lat != 2 || lon != 1 || comment != 3 || start != 1 || amb {
		t.Fatalf("en %d %d %d %d %v", lat, lon, comment, start, amb)
	}

	russian := [][]any{{"долгота", "широта"}, {37.6, 55.7}}
	idx = FindHeaderRow(russian)
	lat, lon, _, _, amb = PickColumns(russian, idx)
	if lat != 1 || lon != 0 || amb {
		t.Fatalf("ru %d %d %v", lat, lon, amb)
	}

	rows := make([][]any, 19)
	for i := range rows {
		rows[i] = []any{""}
	}
	rows = append(rows, []any{"широта", "долгота"})
	if FindHeaderRow(rows) != 19 {
		t.Fatal(FindHeaderRow(rows))
	}

	bothInRange := [][]any{{32.7, 51.8}, {32.8, 51.9}, {32.6, 51.7}}
	lat, lon, _, start, amb = PickColumns(bothInRange, -1)
	if lat != 0 || lon != 1 || start != 0 || !amb {
		t.Fatalf("ambiguous %d %d %d %v", lat, lon, start, amb)
	}

	withHeight := [][]any{{55.7, 37.6, 150}, {55.8, 37.7, 160}, {48.2, 32.1, 140}}
	lat, lon, _, _, amb = PickColumns(withHeight, -1)
	if lat != 0 || lon != 1 || !amb {
		t.Fatalf("height stole lon: %d %d %v", lat, lon, amb)
	}

	outside := [][]any{{37.6, 55.7}, {120.4, 48.2}, {100.1, 40.0}}
	lat, lon, _, _, amb = PickColumns(outside, -1)
	if lat != 1 || lon != 0 || amb {
		t.Fatalf("outside90 %d %d %v", lat, lon, amb)
	}
}

func TestGroupsAndSkips(t *testing.T) {
	rows := [][]any{
		{"Lat", "Lon", "Alt"},
		{55.0, 37.0, "ok"},
		{55.1, 37.1, "ok2"},
		{},
		{},
		{55.2, 37.2, "  x  "},
		{"мусор", "нет", ""},
		{95.0, 10.0, "bad"},
	}
	res := GroupsFromRows(rows)
	if res.Code != "" {
		t.Fatal(res.Error)
	}
	if res.Stats.Groups != 2 || res.Stats.PointsLoaded != 3 {
		t.Fatalf("stats %+v", res.Stats)
	}
	if res.Stats.SkipReasons["not_a_number"] != 1 || res.Stats.SkipReasons["out_of_range"] != 1 {
		t.Fatalf("skips %+v", res.Stats.SkipReasons)
	}
	if res.Groups[1][0].Comment != "  x  " {
		t.Fatalf("spaces lost: %q", res.Groups[1][0].Comment)
	}
	if res.Stats.Ambiguous {
		t.Fatal("header must not be ambiguous")
	}
}

func TestRoundTripSpecial(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "round.xlsx")
	comment := "  <a & b> \"кавычки\" 😀 \x00\x01хвост"
	pts := []domain.Point{{Lat: 51.5, Lon: 32.7, Comment: comment}}
	if err := WriteTrackXLSX(path, pts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".tmp"); err == nil {
		t.Fatal("temp file left behind")
	}
	res := LoadGroups(path)
	if res.Code != "" {
		t.Fatal(res.Code, res.Error)
	}
	got := res.Groups[0][0].Comment
	want := "  <a & b> \"кавычки\" 😀 хвост"
	if got != want {
		t.Fatalf("comment %q want %q", got, want)
	}
	if res.Groups[0][0].Lat != 51.5 || res.Groups[0][0].Lon != 32.7 {
		t.Fatalf("coords %+v", res.Groups[0][0])
	}
}

func TestXMLText(t *testing.T) {
	if XMLText("a\x00<\x0b>") != "a&lt;&gt;" {
		t.Fatal(XMLText("a\x00<\x0b>"))
	}
}

func TestErrorsDiffer(t *testing.T) {
	dir := t.TempDir()
	missing := LoadGroups(filepath.Join(dir, "nope.xlsx"))
	if missing.Code != CodeNotFile {
		t.Fatal(missing.Code)
	}
	renamed := filepath.Join(dir, "notes.xlsx")
	if err := os.WriteFile(renamed, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	broken := LoadGroups(renamed)
	if broken.Code != CodeBadZip {
		t.Fatal(broken.Code, broken.Error)
	}
	if broken.Error == missing.Error {
		t.Fatal("messages must differ")
	}
	txt := filepath.Join(dir, "notes.txt")
	os.WriteFile(txt, []byte("x"), 0o644)
	if LoadGroups(txt).Code != CodeNotXLSX {
		t.Fatal(LoadGroups(txt).Code)
	}
}

func TestSampleFiles(t *testing.T) {
	// Workbooks sit next to the module: <repo>/2. coordinates.xlsx.
	// go test's cwd is this package, three levels down.
	base, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	samples := []struct {
		name                        string
		points                      int
		firstLat, firstLon, lastLat float64
		firstC, lastC               string
	}{
		{"2.coordinates.xlsx", 59, 49.0932187, 35.7234977, 50.7203505, "182", "313"},
		{"3.coordinates.xlsx", 52, 49.0540706, 35.5298832, 52.9965838, "138.42", "31"},
	}
	// last lon filled below
	lastLon := []float64{45.5132374, 50.551512}
	for i, s := range samples {
		path := filepath.Join(base, s.name)
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("sample missing %s: %v", path, err)
		}
		res := LoadGroups(path)
		if res.Code != "" {
			t.Fatalf("%s: %s %s", s.name, res.Code, res.Error)
		}
		st := res.Stats
		if st.PointsLoaded != s.points || st.Groups != 1 || st.Ambiguous || st.LatColumn != 0 || st.LonColumn != 1 {
			t.Fatalf("%s stats %+v", s.name, st)
		}
		if st.PointsSkipped != 0 {
			t.Fatalf("%s skipped %d", s.name, st.PointsSkipped)
		}
		g := res.Groups[0]
		if g[0].Lat != s.firstLat || g[0].Lon != s.firstLon || g[0].Comment != s.firstC {
			t.Fatalf("%s first %+v", s.name, g[0])
		}
		last := g[len(g)-1]
		if last.Lat != s.lastLat || last.Lon != lastLon[i] || last.Comment != s.lastC {
			t.Fatalf("%s last %+v", s.name, last)
		}
		// Round-trip must reproduce coordinates and comments.
		out := filepath.Join(t.TempDir(), "out.xlsx")
		if err := WriteTrackXLSX(out, g); err != nil {
			t.Fatal(err)
		}
		again := LoadGroups(out)
		if again.Code != "" || again.Stats.PointsLoaded != s.points {
			t.Fatalf("round %s %+v %s", s.name, again.Stats, again.Error)
		}
		for j := range g {
			if again.Groups[0][j].Lat != g[j].Lat || again.Groups[0][j].Lon != g[j].Lon || again.Groups[0][j].Comment != g[j].Comment {
				t.Fatalf("mismatch row %d got %+v want %+v", j, again.Groups[0][j], g[j])
			}
		}
	}
}

func TestBlankGroupsMultiple(t *testing.T) {
	rows := [][]any{
		{"lat", "lon", "comment"},
		{1.0, 2.0, "a"},
		{1.1, 2.1, "b"},
		{"", "", ""},
		{3.0, 4.0, "c"},
	}
	res := GroupsFromRows(rows)
	if res.Stats.Groups != 2 {
		t.Fatal(res.Stats.Groups)
	}
	tracks, stats, err := func() ([]domain.Track, domain.LoadStats, error) {
		// name helper via a real file
		return nil, res.Stats, nil
	}()
	_ = tracks
	_ = stats
	_ = err
}
