//go:build !demo

package main

const demo = false

func setUp() (cleanUp func(), err error) { return func() {}, nil }
