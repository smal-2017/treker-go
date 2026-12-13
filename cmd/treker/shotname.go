package main

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
)

var shotIndex = regexp.MustCompile(`(?i)^map_(\d+)\.[a-z0-9]+$`)
var profileIndex = regexp.MustCompile(`(?i)^profile_(\d+)\.[a-z0-9]+$`)

// nextIndexedName is the next map_NNN.png that is not already in dir.
func nextIndexedName(dir string) string {
	maxN := 0
	entries, err := os.ReadDir(dir)
	if err == nil {
		for _, entry := range entries {
			match := shotIndex.FindStringSubmatch(entry.Name())
			if match == nil {
				continue
			}
			n, err := strconv.Atoi(match[1])
			if err == nil && n > maxN {
				maxN = n
			}
		}
	}
	return fmt.Sprintf("map_%03d.png", maxN+1)
}

func nextProfileName(dir string) string {
	maxN := 0
	entries, err := os.ReadDir(dir)
	if err == nil {
		for _, entry := range entries {
			match := profileIndex.FindStringSubmatch(entry.Name())
			if match == nil {
				continue
			}
			n, err := strconv.Atoi(match[1])
			if err == nil && n > maxN {
				maxN = n
			}
		}
	}
	return fmt.Sprintf("profile_%03d.png", maxN+1)
}
