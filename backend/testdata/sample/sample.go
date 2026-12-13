// Package sample is a small module with a dependency, to check the sandbox with.
package sample

// Offset is how many items precede the page, counted from 1.
func Offset(page, limit int) int { return (page - 1) * limit }
