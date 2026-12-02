package launch

import "github.com/claytoncasey01/conn/internal/termapp"

// Places is places, for the tests of its table.
func Places(app termapp.App) (string, string) {
	return places(app)
}
