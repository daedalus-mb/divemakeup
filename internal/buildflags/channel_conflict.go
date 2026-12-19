//go:build mas && msstore

package buildflags

// Compile-time mutual exclusion guard: "mas" and "msstore" build tags MUST NEVER be combined.
var _ = buildTagsMASAndMSStoreAreMutuallyExclusive
