package httpapi

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/takumu-dev/kait/internal/endpoint"
	"github.com/takumu-dev/kait/internal/platform/id"
)

type endpointJSON struct {
	ID          string    `json:"id"`
	ConsumerID  string    `json:"consumer_id"`
	URL         string    `json:"url"`
	Description string    `json:"description"`
	EventTypes  []string  `json:"event_types"`
	State       string    `json:"state"`
	Secret      string    `json:"secret,omitempty"` // only in the create response
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func toEndpointJSON(e endpoint.Endpoint) endpointJSON {
	return endpointJSON{
		ID: id.Format(id.Endpoint, e.ID), ConsumerID: id.Format(id.Consumer, e.ConsumerID),
		URL: e.URL, Description: e.Description, EventTypes: e.EventTypes, State: string(e.State),
		CreatedAt: e.CreatedAt.UTC(), UpdatedAt: e.UpdatedAt.UTC(),
	}
}

type endpointInput struct {
	URL         optional[string]   `json:"url"`
	Description optional[string]   `json:"description"`
	EventTypes  optional[[]string] `json:"event_types"`
}

func createEndpoint(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in endpointInput
		if !decode(w, r, &in) {
			return
		}
		for _, f := range []struct {
			name string
			null bool
		}{{"url", in.URL.null()}, {"description", in.Description.null()}, {"event_types", in.EventTypes.null()}} {
			if f.null {
				writeProblem(w, http.StatusUnprocessableEntity, "validation", f.name+": cannot be null")
				return
			}
		}
		e, err := endpoint.CreateEndpoint(r.Context(), pool, tenantOf(r), r.PathValue("consumer"), endpoint.NewEndpoint{
			URL: in.URL.or(""), Description: in.Description.or(""), EventTypes: in.EventTypes.or(nil),
		})
		if err != nil {
			writeError(w, r, err)
			return
		}
		out := toEndpointJSON(e)
		out.Secret = e.Secret
		writeJSON(w, http.StatusCreated, out)
	}
}

func listEndpoints(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, ok := readPage(w, r, id.Endpoint)
		if !ok {
			return
		}
		eps, more, err := endpoint.ListEndpoints(r.Context(), pool, tenantOf(r), r.PathValue("consumer"), page)
		if err != nil {
			writeError(w, r, err)
			return
		}
		out := make([]endpointJSON, len(eps))
		for i, e := range eps {
			out[i] = toEndpointJSON(e)
		}
		writeList(w, out, more, func(e endpointJSON) string { return e.ID })
	}
}

func getEndpoint(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		e, err := endpoint.EndpointByRef(r.Context(), pool, tenantOf(r), r.PathValue("consumer"), r.PathValue("endpoint"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toEndpointJSON(e))
	}
}

func getEndpointSecret(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		e, err := endpoint.EndpointByRef(r.Context(), pool, tenantOf(r), r.PathValue("consumer"), r.PathValue("endpoint"))
		if err != nil {
			writeError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"key": e.Secret})
	}
}

type endpointPatch struct {
	URL         optional[string]   `json:"url"`
	Description optional[string]   `json:"description"`
	EventTypes  optional[[]string] `json:"event_types"`
	State       optional[string]   `json:"state"`
}

func updateEndpoint(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in endpointPatch
		if !decode(w, r, &in) {
			return
		}
		var ch endpoint.EndpointChange
		for _, f := range []struct {
			name string
			null bool
		}{{"url", in.URL.null()}, {"description", in.Description.null()}, {"event_types", in.EventTypes.null()}, {"state", in.State.null()}} {
			if f.null {
				writeProblem(w, http.StatusUnprocessableEntity, "validation", f.name+": cannot be null")
				return
			}
		}
		ch.URL, ch.Description, ch.EventTypes = in.URL.value, in.Description.value, in.EventTypes.value
		if in.State.value != nil {
			s := endpoint.State(*in.State.value)
			ch.State = &s
		}
		e, err := endpoint.UpdateEndpoint(r.Context(), pool, tenantOf(r), r.PathValue("consumer"), r.PathValue("endpoint"), ch)
		if err != nil {
			writeError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toEndpointJSON(e))
	}
}

func deleteEndpoint(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := endpoint.DeleteEndpoint(r.Context(), pool, tenantOf(r), r.PathValue("consumer"), r.PathValue("endpoint")); err != nil {
			writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
