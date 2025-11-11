package main

import (
	"testing"
)

func TestSplitePath(t *testing.T) {
	t.Log(expandPaths([]string{"a/b|e|d|f/c"}))
	t.Log(expandPaths([]string{"a/e/d/b|e|d|f"}))
	t.Log(expandPaths([]string{"a/e/d/b|e|d|f/vv|dd|ss|/dsad|dsads|dadasd"}))
	t.Log(expandPaths([]string{"a/b/c/d"}))
	t.Log(expandPaths([]string{"ab|e|d|f/c/d/e", "a/e/d/b|e|d|f"}))
}
