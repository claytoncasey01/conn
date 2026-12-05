package hosted

func ReadAs(dir string, uid int) ([]Record, error) { return readAs(dir, uid) }

const (
	MaxNameBytes = maxNameBytes
	MaxDirBytes  = maxDirBytes
)

func MaxFileBytes() int { return int(maxFileBytes()) }
