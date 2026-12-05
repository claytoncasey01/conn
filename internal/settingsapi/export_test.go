package settingsapi

func (a *API) BrowseWaiting() int { return a.browsing.Waiting(struct{}{}) }

func (a *API) RexSessionsWaiting() int { return a.listing.Waiting(struct{}{}) }

const MaxRexErrorUnits = maxRexErrorUnits
