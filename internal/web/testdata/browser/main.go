package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"openllmrouter/internal/web"
	"sync"
)

func main() {
	h, err := web.New()
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/dashboard/", h)
	preferences := map[string]map[string]string{}
	var mutex sync.Mutex
	auth := func(f http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer test-router-token" {
				w.WriteHeader(401)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			f(w, r)
		}
	}
	mux.HandleFunc("/admin/state", auth(func(w http.ResponseWriter, r *http.Request) {
		var response map[string]any
		if err := json.Unmarshal([]byte(`{
    "snapshot":{"offerings":[{"provider_id":"alpha","model_id":"m-raw","canonical_id":"maker/model","tier":"verified_free","reason":"zero fees","capabilities":{"tools":true,"context":32768}},{"provider_id":"beta","model_id":"m2","canonical_id":"maker/model","tier":"verified_free","reason":"zero fees","capabilities":{"tools":true}},{"provider_id":"beta","model_id":"paid","canonical_id":"beta/paid","tier":"paid","reason":"price > 0","capabilities":{}}],"providers":[{"id":"alpha","count":1,"verified_free":1,"last_success":"2026-12-31T20:00:00Z"},{"id":"beta","count":2,"verified_free":1,"error":"test error"}]},
    "available_models":["maker/model"],"history":[{"at":"2026-12-31T20:00:00Z","request_id":"r1","attempt_number":1,"selection_reason":"test reason","offering":{"provider_id":"alpha","model_id":"m-raw","canonical_id":"maker/model"},"success":true,"status":200,"duration_ns":500000000,"ttfb_ns":30000000,"output_tokens":30}],"stats":{"offerings":[{"provider_id":"alpha","model_id":"m-raw","score":{"score":42,"metrics":{"attempts":1,"eligible_attempts":1,"success_rate":1,"p50_ms":500,"p95_ms":500}}}],"quotas":[{"group":"alpha","requests_per_minute":10,"minute_used":1,"requests_per_day":50,"daily_used":2}]}}`), &response); err != nil {
			panic(err)
		}
		mutex.Lock()
		defer mutex.Unlock()
		response["preferences"] = preferences
		json.NewEncoder(w).Encode(response)
	}))
	mux.HandleFunc("/admin/preference", auth(func(w http.ResponseWriter, r *http.Request) {
		var request map[string]string
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			w.WriteHeader(400)
			return
		}
		mutex.Lock()
		defer mutex.Unlock()
		if request["provider_id"] == "" {
			delete(preferences, request["model"])
		} else {
			preferences[request["model"]] = map[string]string{"provider_id": request["provider_id"], "model_id": request["model_id"]}
		}
		json.NewEncoder(w).Encode(map[string]any{"preferences": preferences})
	}))
	mux.HandleFunc("/admin/export", auth(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"history":[],"stats":{}}`) }))
	mux.HandleFunc("/admin/sync", auth(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{}`) }))
	mux.HandleFunc("/admin/config", auth(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"providers":[{"id":"alpha","enabled":true}]}`)
	}))
	mux.HandleFunc("/v1/chat/completions", auth(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"choices":[{"message":{"content":"Hello, user!"}}]}`)
	}))
	if err := http.ListenAndServe("127.0.0.1:17809", mux); err != nil {
		panic(err)
	}
}
