package reviews

const (
	maxUnsurePosts = 20
	clockSkewMs    = 5 * 60_000
)

const (
	textPostChecking = "checking whether GitHub took the review: try again after the next poll"
	textPostTooMany  = "too many reviews are being posted or checked: try again after the next poll"
)

type unsurePost struct {
	sentAt   float64
	verdict  Verdict
	checking bool
}

func (r *Reviews) held(key string, launch *Launch) bool {
	target := launchID{key: key, at: launch.At}
	_, unsure := r.unsure[target]

	return anyOf(r.posting[target], unsure)
}

func (r *Reviews) checkUnsure(polledAt float64, login string) {
	if login == "" {
		return
	}

	for target, unsure := range r.unsure {
		if r.launchOf(target) == nil {
			delete(r.unsure, target)

			continue
		}

		_, known := r.pullOf(target.key)
		if anyOf(unsure.checking, !known, unsure.sentAt >= polledAt) {
			continue
		}

		unsure.checking = true
		r.unsure[target] = unsure

		r.spawn(func() { r.checkPost(target, unsure, login) })
	}
}

func (r *Reviews) checkPost(target launchID, sent unsurePost, login string) {
	parts, _ := ParseKey(target.key)

	var (
		found []PostedReview
		err   error
	)

	r.outside(func() {
		found, err = r.deps.Gh.MyReviews(r.ctx, parts.Repo, parts.Number, login)
	})

	if err != nil {
		r.logf("reviews: whether GitHub took the review of %s is not known %v", target.key, err)

		if unsure, still := r.unsure[target]; still {
			unsure.checking = false
			r.unsure[target] = unsure
		}

		return
	}

	delete(r.unsure, target)

	launch := r.launchOf(target)
	if launch != nil && launch.Draft != nil {
		if review, took := tookPost(found, launch.Draft.Commit, sent.sentAt); took {
			r.markPosted(launch, review.SubmittedAt, review.URL, sent.verdict)
		}
	}

	r.bump()
}

func tookPost(mine []PostedReview, commit string, sentAt float64) (PostedReview, bool) {
	var (
		newest PostedReview
		found  bool
	)

	for _, review := range mine {
		if anyOf(review.Commit != commit, review.SubmittedAt < sentAt-clockSkewMs) {
			continue
		}

		if anyOf(!found, review.SubmittedAt > newest.SubmittedAt) {
			newest, found = review, true
		}
	}

	return newest, found
}

func (r *Reviews) markPosted(
	launch *Launch, postedAt float64, url string, verdict Verdict,
) *string {
	var shown *string

	if url != "" {
		shown = &url
	}

	launch.Draft.PostedAt, launch.Draft.URL, launch.Draft.SetAside = &postedAt, shown, nil
	launch.Draft.PostedVerdict = &verdict

	r.save()
	r.bump()

	return shown
}
