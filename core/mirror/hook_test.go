package mirror

// SetAfterPrepare lets the external tests act between the emptiness check and the first write.
func SetAfterPrepare(f func(dir string)) { afterPrepare = f }
