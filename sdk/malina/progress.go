package malina

// ProgressFunc receives process-global sampling progress for subsequent image,
// video, and DGL generation. SecondsPerStep is the native time for the completed
// step. Loading events are available through request-local GenerationProgress.
// The function can be called concurrently and must be concurrency-safe.
type ProgressFunc func(step int, steps int, secondsPerStep float32)

// DiscardProgress discards process-global sampling progress.
var DiscardProgress ProgressFunc = func(step int, steps int, secondsPerStep float32) {}
