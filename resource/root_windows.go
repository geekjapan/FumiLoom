package resource

// os.Root opens Windows files relative to a directory handle. Root.Open then
// checks the type of that handle before reading.
const localRootSupported = true
const localReadFlags = 0
