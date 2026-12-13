package domain

import "path/filepath"

// GroupTrackName называет трек так же, как окно:
// «file.xlsx» для единственной группы и «file.xlsx (группа N)», если групп несколько.
func GroupTrackName(path string, groupIndex, groupCount int) string {
	base := filepath.Base(path)
	if groupCount > 1 {
		return base + " (группа " + itoa(groupIndex) + ")"
	}
	return base
}
