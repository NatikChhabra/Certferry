//go:build !unix

package javaconn

import "io/fs"

func chownLike(string, fs.FileInfo) {}
