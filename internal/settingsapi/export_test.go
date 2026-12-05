package settingsapi

// BrowseWaiting is how many presses wait for the browse in flight.
func (a *API) BrowseWaiting() int { return a.browsing.Waiting(struct{}{}) }

// RexSessionsWaiting is how many requests wait for the Rex sessions list.
func (a *API) RexSessionsWaiting() int { return a.listing.Waiting(struct{}{}) }

// MaxRexErrorUnits is the most units of a Rex error the route keeps.
const MaxRexErrorUnits = maxRexErrorUnits
