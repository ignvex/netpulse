package diag

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"netpulse/internal/middleware"
	"netpulse/internal/netguard"
)

const (
	dnsQueryTimeout = 3 * time.Second
	maxDNSRecords   = 32
	maxTXTLen       = 1024
)

// DNSRequest specifies the POST /api/v1/dns payload.
type DNSRequest struct {
	Domain   string `json:"domain"`
	Type     string `json:"type"`
	Resolver string `json:"resolver"`
}

// DNSRecord represents a single resolved DNS resource value.
type DNSRecord struct {
	Type     string `json:"type"`
	Value    string `json:"value"`
	Priority uint16 `json:"priority,omitempty"`
}

// DNSResponse is returned by POST /api/v1/dns.
type DNSResponse struct {
	OK            bool        `json:"ok"`
	Domain        string      `json:"domain"`
	RecordType    string      `json:"record_type"`
	Resolver      string      `json:"resolver"`
	ResolverLabel string      `json:"resolver_label"`
	Status        string      `json:"status"`
	Records       []DNSRecord `json:"records"`
	DurationMs    float64     `json:"duration_ms"`
}

// HandleDNS serves POST /api/v1/dns.
func (s *Service) HandleDNS(w http.ResponseWriter, r *http.Request) {
	var req DNSRequest
	if status, code, err := middleware.DecodeStrictJSON(w, r, middleware.MaxJSONBodyBytes, &req); err != nil {
		middleware.WriteJSONError(w, status, code, err.Error())
		return
	}

	domain, err := netguard.NormalizeAndValidateDomain(req.Domain)
	if err != nil {
		middleware.WriteJSONError(w, http.StatusBadRequest, "INVALID_DOMAIN", "domain must be a valid public FQDN (max 253 chars)")
		return
	}

	qType := strings.ToUpper(strings.TrimSpace(req.Type))
	if qType == "" {
		qType = "A"
	}
	if !isSupportedDNSType(qType) {
		middleware.WriteJSONError(w, http.StatusBadRequest, "INVALID_RECORD_TYPE", "record type must be one of A, AAAA, CNAME, MX, TXT, NS")
		return
	}

	resolver, resolverKey, resolverLabel, ok := s.selectResolver(req.Resolver)
	if !ok {
		middleware.WriteJSONError(w, http.StatusBadRequest, "INVALID_RESOLVER", "resolver must be system, 1.1.1.1 (cloudflare), or 8.8.8.8 (google)")
		return
	}

	if err := s.gate.Acquire(r.Context()); err != nil {
		middleware.WriteJSONError(w, http.StatusServiceUnavailable, "PROBE_BUSY", "diagnostic engine busy; please retry momentarily")
		return
	}
	defer s.gate.Release()

	ctx, cancel := context.WithTimeout(r.Context(), dnsQueryTimeout)
	defer cancel()

	start := time.Now()
	records, statusStr, queryErr := executeDNSLookup(ctx, resolver, domain, qType)
	elapsedMs := roundMs(time.Since(start))

	if queryErr != nil {
		var dnsErr *net.DNSError
		if errors.Is(queryErr, context.DeadlineExceeded) || (errors.As(queryErr, &dnsErr) && dnsErr.IsTimeout) {
			middleware.WriteJSONError(w, http.StatusGatewayTimeout, "DNS_TIMEOUT", "DNS lookup exceeded 3s timeout")
			return
		}
		middleware.WriteJSONError(w, http.StatusBadGateway, "DNS_LOOKUP_FAILED", "upstream DNS query failed")
		return
	}

	middleware.WriteJSON(w, http.StatusOK, DNSResponse{
		OK:            true,
		Domain:        domain,
		RecordType:    qType,
		Resolver:      resolverKey,
		ResolverLabel: resolverLabel,
		Status:        statusStr,
		Records:       records,
		DurationMs:    elapsedMs,
	})
}

func isSupportedDNSType(qType string) bool {
	switch qType {
	case "A", "AAAA", "CNAME", "MX", "TXT", "NS":
		return true
	default:
		return false
	}
}

func (s *Service) selectResolver(raw string) (*net.Resolver, string, string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "system", "default":
		return s.systemResolver, "system", "System Default Resolver", true
	case "1.1.1.1", "1.1.1.1:53", "cloudflare":
		return s.cloudflareResolver, "1.1.1.1", "Cloudflare (1.1.1.1:53)", true
	case "8.8.8.8", "8.8.8.8:53", "google":
		return s.googleResolver, "8.8.8.8", "Google Public DNS (8.8.8.8:53)", true
	default:
		return nil, "", "", false
	}
}

func executeDNSLookup(ctx context.Context, res *net.Resolver, domain, qType string) ([]DNSRecord, string, error) {
	records := make([]DNSRecord, 0, 4)

	switch qType {
	case "A":
		addrs, err := res.LookupNetIP(ctx, "ip4", domain)
		if err != nil {
			return classifyDNSError(err)
		}
		for _, a := range addrs {
			u := a.Unmap()
			if u.Is4() {
				records = append(records, DNSRecord{Type: "A", Value: u.String()})
				if len(records) >= maxDNSRecords {
					break
				}
			}
		}

	case "AAAA":
		addrs, err := res.LookupNetIP(ctx, "ip6", domain)
		if err != nil {
			return classifyDNSError(err)
		}
		for _, a := range addrs {
			if a.Is6() && !a.Is4In6() {
				records = append(records, DNSRecord{Type: "AAAA", Value: a.String()})
				if len(records) >= maxDNSRecords {
					break
				}
			}
		}

	case "CNAME":
		cname, err := res.LookupCNAME(ctx, domain)
		if err != nil {
			return classifyDNSError(err)
		}
		cleaned := strings.TrimSuffix(strings.TrimSpace(cname), ".")
		if cleaned != "" && !strings.EqualFold(cleaned, domain) {
			records = append(records, DNSRecord{Type: "CNAME", Value: cleaned})
		}

	case "MX":
		mxs, err := res.LookupMX(ctx, domain)
		if err != nil {
			return classifyDNSError(err)
		}
		sort.Slice(mxs, func(i, j int) bool {
			if mxs[i].Pref != mxs[j].Pref {
				return mxs[i].Pref < mxs[j].Pref
			}
			return mxs[i].Host < mxs[j].Host
		})
		for _, mx := range mxs {
			host := strings.TrimSuffix(strings.TrimSpace(mx.Host), ".")
			if host == "" {
				continue
			}
			records = append(records, DNSRecord{
				Type:     "MX",
				Value:    host,
				Priority: mx.Pref,
			})
			if len(records) >= maxDNSRecords {
				break
			}
		}

	case "TXT":
		txts, err := res.LookupTXT(ctx, domain)
		if err != nil {
			return classifyDNSError(err)
		}
		for _, txt := range txts {
			records = append(records, DNSRecord{
				Type:  "TXT",
				Value: truncateASCII(txt, maxTXTLen),
			})
			if len(records) >= maxDNSRecords {
				break
			}
		}

	case "NS":
		nss, err := res.LookupNS(ctx, domain)
		if err != nil {
			return classifyDNSError(err)
		}
		for _, ns := range nss {
			host := strings.TrimSuffix(strings.TrimSpace(ns.Host), ".")
			if host == "" {
				continue
			}
			records = append(records, DNSRecord{Type: "NS", Value: host})
			if len(records) >= maxDNSRecords {
				break
			}
		}
	}

	if len(records) == 0 {
		return []DNSRecord{}, "NODATA", nil
	}
	return records, "NOERROR", nil
}

func classifyDNSError(err error) ([]DNSRecord, string, error) {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && (dnsErr.IsNotFound || (dnsErr.IsTemporary && strings.Contains(strings.ToLower(dnsErr.Err), "no such host"))) {
		return []DNSRecord{}, "NXDOMAIN_OR_NODATA", nil
	}
	return nil, "", err
}
