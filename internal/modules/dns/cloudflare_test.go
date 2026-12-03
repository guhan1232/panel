package dns

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	cf "github.com/cloudflare/cloudflare-go/v4"
	"github.com/cloudflare/cloudflare-go/v4/option"
)

type cfTransport func(*http.Request) (*http.Response, error)

func (f cfTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCloudflareUpdateKeepsRecordID(t *testing.T) {
	for _, mode := range []string{"success", "invalid-type", "empty-id", "provider-error", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			old := Record{ID: "existing-id", Name: "*.example.com", Type: "A", Value: "192.0.2.1", TTL: 600}
			stored := old
			var methods []string
			hc := &http.Client{Transport: cfTransport(func(r *http.Request) (*http.Response, error) {
				methods = append(methods, r.Method)
				status, body := 200, ""
				switch {
				case r.Method == "GET" && r.URL.Path == "/zones":
					body = `{"success":true,"result":[{"id":"zone-id","name":"example.com"}],"result_info":{"page":1,"per_page":20,"count":1,"total_count":1,"total_pages":1}}`
				case r.Method == "PUT" && r.URL.Path == "/zones/zone-id/dns_records/existing-id":
					var payload struct {
						Name, Type, Content string
						TTL                 int
					}
					if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
						t.Fatal(err)
					}
					if payload.Name != "*.example.com" || payload.Type != "A" || payload.Content != "192.0.2.2" || payload.TTL != 300 {
						t.Fatalf("update payload: %+v", payload)
					}
					if mode == "timeout" {
						return nil, context.DeadlineExceeded
					}
					if mode == "provider-error" {
						status, body = 400, `{"success":false,"errors":[{"code":1004,"message":"rejected"}]}`
					} else {
						stored.Value, stored.TTL = payload.Content, payload.TTL
						body = `{"success":true,"result":{"id":"existing-id","name":"*.example.com","type":"A","content":"192.0.2.2","ttl":300}}`
					}
				default:
					t.Fatalf("unexpected request (delete/create forbidden): %s %s", r.Method, r.URL)
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			})}
			p := &cloudflareProvider{c: cf.NewClient(option.WithAPIToken("offline-token"), option.WithBaseURL("https://cloudflare.invalid/"), option.WithHTTPClient(hc), option.WithMaxRetries(0))}
			typ, id := "A", old.ID
			if mode == "invalid-type" {
				typ = "UNSUPPORTED"
			}
			if mode == "empty-id" {
				id = ""
			}
			err := p.UpdateRecord("example.com", id, "*", typ, "192.0.2.2", 300)
			if mode == "success" {
				if err != nil || stored.ID != old.ID || stored.Value != "192.0.2.2" {
					t.Fatalf("update: %+v %v", stored, err)
				}
			} else if err == nil || !reflect.DeepEqual(stored, old) {
				t.Fatalf("failed update changed record: %+v %v", stored, err)
			}
			if mode == "invalid-type" || mode == "empty-id" {
				if len(methods) != 0 {
					t.Fatalf("validation performed requests: %v", methods)
				}
			} else if !reflect.DeepEqual(methods, []string{"GET", "PUT"}) {
				t.Fatalf("requests: %v", methods)
			}
		})
	}
}

func TestCloudflareUpdateSupportedTypes(t *testing.T) {
	for _, typ := range []string{"A", "AAAA", "CNAME", "TXT", "MX", "NS"} {
		t.Run(typ, func(t *testing.T) {
			updates := 0
			hc := &http.Client{Transport: cfTransport(func(r *http.Request) (*http.Response, error) {
				body := `{"success":true,"result":[{"id":"z","name":"example.com"}],"result_info":{"page":1,"total_pages":1}}`
				if r.Method != "GET" {
					if r.Method != "PUT" {
						t.Fatalf("unexpected method: %s", r.Method)
					}
					var p map[string]any
					if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
						t.Fatal(err)
					}
					if p["type"] != typ {
						t.Fatalf("type: %v", p)
					}
					if typ == "MX" && p["priority"] != float64(10) {
						t.Fatalf("MX priority: %v", p)
					}
					updates++
					body = `{"success":true,"result":{"id":"id","type":"` + typ + `"}}`
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			})}
			p := &cloudflareProvider{c: cf.NewClient(option.WithAPIToken("offline-token"), option.WithHTTPClient(hc), option.WithMaxRetries(0))}
			if err := p.UpdateRecord("example.com", "id", "www", strings.ToLower(typ), "value", 600); err != nil || updates != 1 {
				t.Fatalf("update: %d %v", updates, err)
			}
		})
	}
}
