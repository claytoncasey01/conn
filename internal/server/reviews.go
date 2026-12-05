package server

import (
	"context"
	"net/http"

	"github.com/claytoncasey01/conn/internal/js"
	"github.com/claytoncasey01/conn/internal/myprs"
	"github.com/claytoncasey01/conn/internal/reviews"
)

type tabHandler func(ctx context.Context, route string, body *js.Object) (reviews.Reply, error)

// Every route needs Conn's header: a custom header forces a CORS preflight.
func (s *Server) tabs(w http.ResponseWriter, r *http.Request, urlPath string) bool {
	if route, ours := reviews.RouteOf(urlPath); ours {
		if s.Reviews != nil {
			s.tabPost(w, r, route == reviews.RouteNone, route, s.Reviews.Handle)

			return true
		}
	}

	if route, ours := myprs.RouteOf(urlPath); ours {
		if s.MyPrs != nil {
			s.tabPost(w, r, route == myprs.RouteNone, route, s.MyPrs.Handle)

			return true
		}
	}

	return false
}

func (s *Server) tabPost(w http.ResponseWriter, r *http.Request, none bool, route string,
	handle tabHandler,
) {
	if none {
		sendJSON(w, http.StatusNotFound, errorBody{Error: textNotFound})

		return
	}

	if !ownWrite(r) {
		sendJSON(w, http.StatusForbidden, errorBody{Error: textForbidden})

		return
	}

	body := historyBody(r)

	defer s.recovered(w, r)

	reply, err := handle(context.WithoutCancel(r.Context()), route, body)
	if err != nil {
		if s.Logger != nil {
			s.Logger.Printf("request failed %s %v", r.URL.Path, err)
		}

		sendJSON(w, http.StatusInternalServerError, errorBody{Error: textFailed})

		return
	}

	sendRaw(w, reply.Code, js.Marshal(reply.Body))
}
