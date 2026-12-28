package services

import (
	"net"
	"strings"

	"windshift/internal/config"
	"windshift/internal/operatorcontrols"
	"windshift/internal/utils"
)

// ProxyTrustStatus is the admin-facing verdict on the deployment's proxy trust policy.
type ProxyTrustStatus struct {
	UseProxy          bool                   `json:"use_proxy"`
	ProxyAutoDetected bool                   `json:"proxy_auto_detected"`
	TrustMode         string                 `json:"trust_mode"`
	AdditionalProxies []string               `json:"additional_proxies"`
	InvalidProxies    []string               `json:"invalid_proxies"`
	Affected          bool                   `json:"affected"`
	Status            string                 `json:"status"`
	Summary           string                 `json:"summary"`
	Hint              string                 `json:"hint,omitempty"`
	PrivateClients    []ProxyPeerObservation `json:"private_clients"`
	UnlistedProxies   []ProxyPeerObservation `json:"unlisted_proxies"`
}

// ProxyPeerObservation reports the active policy's decision for an observed peer.
type ProxyPeerObservation struct {
	utils.PeerObservation
	Trusted bool `json:"trusted"`
}

// ProxyTrustDiagnostics is the resolved proxy-trust state reported to administrators.
// Observer is the shared process-local recorder of private peers that are not
// configured proxies.
type ProxyTrustDiagnostics struct {
	Controls          *operatorcontrols.Controls
	UseProxy          bool
	ProxyAutoDetected bool
	Strict            bool
	AdditionalProxies []string
	InvalidProxies    []string
	Observer          *utils.TrustObserver
	// Policy is the running trust policy. The diagnostic uses it to report each
	// observed peer's effective trust under the active mode.
	Policy utils.TrustPolicy
}

// ProxyTrust reports whether this installation is affected by the private-range
// client-IP finding and whether any unlisted proxy is having its headers
// ignored. It is read-only and process-local; in a multi-replica deployment each
// replica reports the peers it has seen. The runtime-diagnostics operator
// control is enforced here so both the unversioned and v2 routes share it.
func (d ProxyTrustDiagnostics) ProxyTrust() (ProxyTrustStatus, error) {
	if err := d.Controls.Check(operatorcontrols.RuntimeDiagnostics); err != nil {
		return ProxyTrustStatus{}, err
	}
	trustMode := config.ProxyTrustModeLegacy
	if d.Strict {
		trustMode = config.ProxyTrustModeStrict
	}
	observations := d.Observer.Snapshot()
	additionalProxies := d.AdditionalProxies
	if additionalProxies == nil {
		additionalProxies = []string{}
	}
	invalidProxies := d.InvalidProxies
	if invalidProxies == nil {
		invalidProxies = []string{}
	}
	privateClients := make([]ProxyPeerObservation, 0, len(observations))
	unlistedProxies := make([]ProxyPeerObservation, 0, len(observations))
	for _, obs := range observations {
		entry := ProxyPeerObservation{
			PeerObservation: obs,
			Trusted:         d.Policy.IsTrusted(net.ParseIP(obs.IP)),
		}
		if obs.Kind == utils.PeerKindUnlistedProxy {
			unlistedProxies = append(unlistedProxies, entry)
		} else {
			privateClients = append(privateClients, entry)
		}
	}

	status := ProxyTrustStatus{
		UseProxy:          d.UseProxy,
		ProxyAutoDetected: d.ProxyAutoDetected,
		TrustMode:         trustMode,
		AdditionalProxies: additionalProxies,
		InvalidProxies:    invalidProxies,
		PrivateClients:    privateClients,
		UnlistedProxies:   unlistedProxies,
	}

	switch {
	case !d.UseProxy:
		status.Status = "disabled"
		status.Summary = "Proxy mode is disabled: forwarding headers are never trusted, so private-address clients cannot spoof their IP."
	case d.Strict && len(unlistedProxies) > 0:
		status.Status = "action_required"
		status.Summary = "Strict trust is enabled, but peers not listed in ADDITIONAL_PROXIES are sending forwarding headers. Their headers are ignored, so their clients are attributed to the proxy address."
		status.Hint = "Confirm each address under unlisted_proxies is really your reverse proxy before adding it to ADDITIONAL_PROXIES — a client can send forwarding headers too. A stable proxy address or a loopback sidecar is safer than trusting an observed address."
	case d.Strict:
		status.Status = "protected"
		status.Summary = "Strict trust is enabled: only loopback and ADDITIONAL_PROXIES may supply forwarding headers. This verdict covers the peers this replica has observed since it started."
	default:
		status.Affected = true
		status.Status = "vulnerable"
		status.Summary = "Legacy proxy trust is active: every private, loopback, and link-local peer is trusted to supply X-Forwarded-For, so a private-network client can choose its own resolved IP and LAN users behind a proxy share one lockout bucket."
		status.Hint = "Upgrades keep legacy trust unless you opt in. To switch, list your verified proxy addresses in ADDITIONAL_PROXIES, set PROXY_TRUST_MODE=strict and restart. Verify each address independently before adding it: clients can send forwarding headers too."
	}

	if len(d.InvalidProxies) > 0 {
		ignored := strings.Join(d.InvalidProxies, ", ")
		note := "These ADDITIONAL_PROXIES entries are not valid IP addresses or CIDR ranges and are ignored: " + ignored + ". "
		switch {
		case !d.UseProxy:
			note += "Proxy mode is disabled, so no forwarded headers are trusted."
		case d.Strict:
			note += "Strict trust trusts only loopback and the parsed entries above."
		default:
			note += "Legacy trust still trusts every private, loopback, and link-local peer in addition to the parsed entries above."
		}
		if status.Hint == "" {
			status.Hint = note
		} else {
			status.Hint = status.Hint + " " + note
		}
	}

	return status, nil
}
