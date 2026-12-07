package arr

import "testing"

func TestDotNetDialect(t *testing.T) {
	// Lookbehind, lookahead, a backreference by name and repeated captures.
	r := Re(`^(?<title>.+?)[-_. ](?:S(?<season>(?<!\d+)\d{1,2}(?!\d+))(?:E(?<episode>\d{2}))+)(?<sep>[.])\k<sep>?`, true)
	m := Match(r, "Show.Name.S01E02E03.720p")
	if m == nil || Val(Group(m, "title")) != "Show.Name" || len(Group(m, "episode").Captures) != 2 {
		t.Fatalf("match %v", m)
	}
	if EndIndex(Group(m, "episode")) != len("Show.Name.S01E02E03") {
		t.Fatalf("end %d", EndIndex(Group(m, "episode")))
	}
}
