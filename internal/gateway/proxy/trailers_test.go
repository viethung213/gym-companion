package proxy

import (
	"net/http"
	"testing"
)

func TestNormalizeNativeTrailersOnly(t *testing.T) {
	t.Parallel()
	response := &http.Response{
		Header: http.Header{
			"Content-Type":            {"application/grpc+proto"},
			"Content-Length":          {"0"},
			"Grpc-Status":             {"9"},
			"Grpc-Message":            {"invalid%20form"},
			"Grpc-Status-Details-Bin": {"AQI="},
			"X-Reason":                {"first", "second"},
		},
	}
	normalizeTrailersOnly(response)
	for _, name := range []string{"Grpc-Status", "Grpc-Message", "Grpc-Status-Details-Bin", "X-Reason"} {
		if response.Header.Get(name) != "" || response.Trailer.Get(name) == "" {
			t.Errorf("got header %v, trailer %v for %s; want terminal metadata", response.Header, response.Trailer, name)
		}
	}
	if len(response.Trailer.Values("X-Reason")) != 2 {
		t.Errorf("got metadata %v, want both values", response.Trailer.Values("X-Reason"))
	}
	if response.Header.Get("Content-Type") != "application/grpc+proto" || response.Header.Get("Content-Length") != "" || response.ContentLength != -1 {
		t.Errorf("got headers %v, length %d; want native content type without a fixed length", response.Header, response.ContentLength)
	}
}

func TestNormalizeLeavesOtherProtocolsUnchanged(t *testing.T) {
	t.Parallel()
	for _, contentType := range []string{"application/grpc-web+proto", "application/connect+proto", "application/json"} {
		t.Run(contentType, func(t *testing.T) {
			response := &http.Response{Header: http.Header{"Content-Type": {contentType}, "Grpc-Status": {"9"}}}
			normalizeTrailersOnly(response)
			if response.Header.Get("Grpc-Status") != "9" || response.Trailer != nil {
				t.Errorf("got headers %v, trailers %v; want original response", response.Header, response.Trailer)
			}
		})
	}
}
