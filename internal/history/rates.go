package history

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// RatesSource is where the default rates come from, and RatesChecked is
// when I last read that page. The page itself shows no date. Rates change;
// override them with --rates.
const (
	RatesSource  = "https://docs.github.com/en/billing/reference/actions-runner-pricing"
	RatesChecked = "2026-12-15"
)

// Runner kinds. Larger runners use custom labels we can't price, so unless
// --rates names the label they're priced as the standard runner of their OS
// and flagged.
const (
	KindLinux      = "linux"
	KindLinuxSlim  = "linux-1-core"
	KindLinuxARM   = "linux-arm64"
	KindWindows    = "windows"
	KindWindowsARM = "windows-arm64"
	KindMacOS      = "macos"
	KindSelfHosted = "self-hosted"
)

// labelPrefix marks a rate for one runner label, as in "label:big-linux".
const labelPrefix = "label:"

// Rates maps a runner kind, or "label:" and a lower-case runner label, to
// USD per minute.
type Rates map[string]float64

// labelKind returns the key of the first of a job's labels that has its own
// rate.
func (r Rates) labelKind(labels []string) (string, bool) {
	for _, l := range labels {
		k := labelPrefix + strings.ToLower(l)
		if _, ok := r[k]; ok {
			return k, true
		}
	}
	return "", false
}

// DefaultRates are GitHub's published per-minute prices for standard
// GitHub-hosted runners (see RatesSource, checked on RatesChecked).
// Self-hosted runners aren't billed per minute by that page, so they're 0.
func DefaultRates() Rates {
	return Rates{
		KindLinuxSlim:  0.002,
		KindLinux:      0.006,
		KindLinuxARM:   0.005,
		KindWindows:    0.010,
		KindWindowsARM: 0.010,
		KindMacOS:      0.062,
		KindSelfHosted: 0,
	}
}

// ParseRates applies overrides like "linux=0.008,label:big-linux=0.042" on top
// of the defaults.
func ParseRates(s string) (Rates, error) {
	r := DefaultRates()
	if strings.TrimSpace(s) == "" {
		return r, nil
	}
	for _, part := range strings.Split(s, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			return nil, fmt.Errorf("rate %q: want kind=usd-per-minute", part)
		}
		if label, isLabel := strings.CutPrefix(k, labelPrefix); isLabel {
			if label == "" {
				return nil, fmt.Errorf("rate %q: no label after %q", part, labelPrefix)
			}
			k = strings.ToLower(k)
		} else if _, known := DefaultRates()[k]; !known {
			return nil, fmt.Errorf("rate %q: unknown runner kind (want one of %s, or %sNAME)", k, strings.Join(DefaultRates().Kinds(), ", "), labelPrefix)
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 {
			return nil, fmt.Errorf("rate %q: not a price", part)
		}
		r[k] = f
	}
	return r, nil
}

// Kinds lists the runner kinds in a stable order.
func (r Rates) Kinds() []string {
	ks := make([]string, 0, len(r))
	for k := range r {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// Classify works out the runner kind from a job's labels. guessed is true
// when the labels don't name a standard runner (a larger runner or a custom
// label), so the price is the standard one for that OS, or Linux.
func Classify(labels []string) (kind string, guessed bool) {
	var all []string
	for _, l := range labels {
		l = strings.ToLower(l)
		if l == "self-hosted" {
			return KindSelfHosted, false
		}
		all = append(all, l)
	}
	j := strings.Join(all, " ")
	arm := strings.Contains(j, "arm")
	switch {
	case strings.Contains(j, "windows"):
		if arm {
			return KindWindowsARM, !standardLabel(all)
		}
		return KindWindows, !standardLabel(all)
	case strings.Contains(j, "macos"):
		return KindMacOS, !standardLabel(all)
	case strings.Contains(j, "ubuntu-slim"):
		return KindLinuxSlim, false
	case strings.Contains(j, "ubuntu") || strings.Contains(j, "linux"):
		if arm {
			return KindLinuxARM, !standardLabel(all)
		}
		return KindLinux, !standardLabel(all)
	}
	return KindLinux, true
}

// standardLabel reports whether a label is one of GitHub's standard runner
// images, like ubuntu-latest, ubuntu-24.04, windows-2025, macos-15,
// macos-26-intel or ubuntu-24.04-arm. Larger runners have names their owners pick.
func standardLabel(labels []string) bool {
	for _, l := range labels {
		for _, prefix := range []string{"ubuntu-", "windows-", "macos-"} {
			rest, ok := strings.CutPrefix(l, prefix)
			if !ok {
				continue
			}
			for _, suffix := range []string{"-arm", "-intel"} {
				rest = strings.TrimSuffix(rest, suffix)
			}
			if rest == "latest" || isVersion(rest) {
				return true
			}
		}
	}
	return false
}

func isVersion(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && c != '.' {
			return false
		}
	}
	return true
}
