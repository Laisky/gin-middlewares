package middlewares

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
)

func TestEnableMetricBoundedRequestLabels(t *testing.T) {
	oldRegisterer, oldGatherer := prometheus.DefaultRegisterer, prometheus.DefaultGatherer
	registry := prometheus.NewRegistry()
	prometheus.DefaultRegisterer, prometheus.DefaultGatherer = registry, registry
	t.Cleanup(func() { prometheus.DefaultRegisterer, prometheus.DefaultGatherer = oldRegisterer, oldGatherer })
	router := gin.New()
	if err := EnableMetric(router, WithBoundedRequestLabels("trusted.example.test")); err != nil {
		t.Fatal(err)
	}
	router.GET("/files/:id", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	for _, path := range []string{"/files/synthetic-private-one", "/files/synthetic-private-two"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "trusted.example.test:8443"
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != 200 {
			t.Fatalf("request status %d", res.Code)
		}
	}
	r := httptest.NewRecorder()
	router.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	text := r.Body.String()
	if r.Code != 200 || strings.Contains(text, "synthetic-private-") || !strings.Contains(text, `url="/files/:id"`) || !strings.Contains(text, `host="trusted.example.test"`) {
		t.Fatal("bounded request labels were not applied at the metrics endpoint")
	}
}
