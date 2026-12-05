package app

import (
	"path/filepath"

	"github.com/claytoncasey01/conn/internal/myprs"
	"github.com/claytoncasey01/conn/internal/reviews"
)

const maxStoreBytes = 16 << 20

type launchStores struct {
	reviews *reviews.File
	myPrs   *myprs.File
}

func readLaunchStores(dataDir string) launchStores {
	stores := launchStores{reviews: reviews.EmptyFile(), myPrs: myprs.EmptyFile()}

	text, read := readStoreText(filepath.Join(dataDir, "reviews.json"), maxStoreBytes)
	if read {
		stores.reviews = reviews.LoadText(text)
	}

	text, read = readStoreText(filepath.Join(dataDir, "myprs.json"), maxStoreBytes)
	if read {
		stores.myPrs = myprs.LoadText(text)
	}

	return stores
}

func readStoreText(path string, maxBytes int64) ([]byte, bool) {
	text, err := readCapped(path, maxBytes+1)
	if err != nil {
		return nil, false
	}

	if int64(len(text)) > maxBytes {
		return nil, false
	}

	return text, true
}
