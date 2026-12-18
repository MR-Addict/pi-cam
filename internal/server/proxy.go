package server

import (
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
)

func newReverseProxy(target string, methods ...string) http.Handler {
	parsed, err := url.Parse(target)
	if err != nil {
		panic("invalid proxy target: " + target)
	}
	proxy := httputil.NewSingleHostReverseProxy(parsed)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		log.Printf("proxy %s %s: %v", r.Method, r.URL.Path, err)
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !slices.Contains(methods, r.Method) {
			w.Header().Set("Allow", joinMethods(methods))
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

func joinMethods(methods []string) string {
	out := ""
	for i, method := range methods {
		if i > 0 {
			out += ", "
		}
		out += method
	}
	return out
}
