//go:build !linux && !android

// Command androidshim is only built for Android; this stub keeps `go build ./...`
// working on developer workstations.
package main

import "fmt"

func main() {
	fmt.Println("androidshim is only supported on Android")
}
