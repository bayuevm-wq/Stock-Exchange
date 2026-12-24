//go:build race

package main

// Server anak ikut dibangun dengan detektor data race.
var buildFlags = []string{"-race"}
