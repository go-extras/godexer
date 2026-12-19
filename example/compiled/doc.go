// Package compiled shows a .gdx scenario compiled into Go code. The file
// hello_gen.go is written by godexer compile from hello.gdx.
package compiled

//go:generate go run ../../cmd/godexer compile hello.gdx -o hello_gen.go
