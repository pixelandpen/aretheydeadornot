package service

import (
	"testing"
	"time"

	"aretheydeadornot-api/internal/models"
)

func TestParseDeathDates_ExtractsDayPrecisionP570(t *testing.T) {
	raw := `{
	  "entities": {
	    "Q7611527": {
	      "claims": {
	        "P570": [
	          {
	            "mainsnak": {
	              "datavalue": {
	                "value": {
	                  "time": "+2026-11-14T00:00:00Z",
	                  "precision": 11
	                }
	              }
	            }
	          }
	        ]
	      }
	    },
	    "Q999999": {
	      "claims": {}
	    }
	  }
	}`

	res, err := ParseDeathDates(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res) != 1 {
		t.Fatalf("expected 1 result, got %d", len(res))
	}
	want := models.NewDateOnly(2026, time.November, 14)
	if res["Q7611527"] != want {
		t.Fatalf("got %v, want %v", res["Q7611527"], want)
	}
}

func TestParseDeathDates_IgnoresLowPrecisionDates(t *testing.T) {
	raw := `{
	  "entities": {
	    "Q123": {
	      "claims": {
	        "P570": [
	          {
	            "mainsnak": {
	              "datavalue": {
	                "value": {
	                  "time": "+2026-00-00T00:00:00Z",
	                  "precision": 9
	                }
	              }
	            }
	          }
	        ]
	      }
	    }
	  }
	}`

	res, err := ParseDeathDates(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(res) != 0 {
		t.Fatalf("expected empty map, got %+v", res)
	}
}
