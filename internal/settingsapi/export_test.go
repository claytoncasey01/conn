package settingsapi

// BrowseWaiting is how many presses wait for the browse in flight.
func (a *API) BrowseWaiting() int { return a.browsing.Waiting(struct{}{}) }

// RexSessionsWaiting is how many requests wait for the Rex sessions list in flight.
func (a *API) RexSessionsWaiting() int { return a.listing.Waiting(struct{}{}) }

// MaxRexErrorUnits is the limit the rex-sessions route keeps on a Rex error.
const MaxRexErrorUnits = maxRexErrorUnits
