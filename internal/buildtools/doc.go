// Package buildtools holds no runtime code. Its tests guard the build setup:
// developer tools are pinned in go.mod and run through "go tool", so local
// runs and CI cannot drift.
package buildtools
