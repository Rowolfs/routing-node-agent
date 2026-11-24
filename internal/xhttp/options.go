// Package xhttp normalizes the Xray 26.6.27 XHTTP client options.
// Field semantics: XTLS/Xray-core v26.6.27 infra/conf/transport_internet.go.
package xhttp

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
)

type Range struct{ From, To int32 }

func (r *Range) UnmarshalJSON(data []byte) error {
	var n int32
	if json.Unmarshal(data, &n) == nil {
		*r = Range{n, n}
		return nil
	}
	var s string
	if json.Unmarshal(data, &s) != nil {
		return errors.New("invalid_xhttp_range")
	}
	parts := strings.Split(s, "-")
	if len(parts) > 2 {
		return errors.New("invalid_xhttp_range")
	}
	a, err := strconv.ParseInt(parts[0], 10, 32)
	if err != nil || a < 0 {
		return errors.New("invalid_xhttp_range")
	}
	b := a
	if len(parts) == 2 {
		b, err = strconv.ParseInt(parts[1], 10, 32)
	}
	if err != nil || b < a {
		return errors.New("invalid_xhttp_range")
	}
	*r = Range{int32(a), int32(b)}
	return nil
}
func (r Range) MarshalJSON() ([]byte, error) {
	if r.From == r.To {
		return json.Marshal(r.From)
	}
	return json.Marshal(strconv.Itoa(int(r.From)) + "-" + strconv.Itoa(int(r.To)))
}

type Xmux struct {
	MaxConcurrency   Range `json:"maxConcurrency"`
	MaxConnections   Range `json:"maxConnections"`
	CMaxReuseTimes   Range `json:"cMaxReuseTimes"`
	HMaxRequestTimes Range `json:"hMaxRequestTimes"`
	HMaxReusableSecs Range `json:"hMaxReusableSecs"`
	HKeepAlivePeriod int64 `json:"hKeepAlivePeriod"`
}
type Options struct {
	XPaddingBytes        Range  `json:"xPaddingBytes"`
	NoGRPCHeader         bool   `json:"noGRPCHeader"`
	NoSSEHeader          bool   `json:"noSSEHeader"`
	ScMaxEachPostBytes   Range  `json:"scMaxEachPostBytes"`
	ScMinPostsIntervalMs Range  `json:"scMinPostsIntervalMs"`
	ScMaxBufferedPosts   int64  `json:"scMaxBufferedPosts"`
	ScStreamUpServerSecs Range  `json:"scStreamUpServerSecs"`
	Xmux                 Xmux   `json:"xmux"`
	XPaddingObfsMode     bool   `json:"xPaddingObfsMode"`
	XPaddingKey          string `json:"xPaddingKey"`
	XPaddingHeader       string `json:"xPaddingHeader"`
	XPaddingPlacement    string `json:"xPaddingPlacement"`
	XPaddingMethod       string `json:"xPaddingMethod"`
	UplinkHTTPMethod     string `json:"uplinkHTTPMethod"`
	SessionIDPlacement   string `json:"sessionIDPlacement"`
	SessionIDKey         string `json:"sessionIDKey"`
	SeqPlacement         string `json:"seqPlacement"`
	SeqKey               string `json:"seqKey"`
	UplinkDataPlacement  string `json:"uplinkDataPlacement"`
	UplinkDataKey        string `json:"uplinkDataKey"`
	UplinkChunkSize      Range  `json:"uplinkChunkSize"`
	ServerMaxHeaderBytes int32  `json:"serverMaxHeaderBytes"`
	SessionIDTable       string `json:"sessionIDTable"`
	SessionIDLength      Range  `json:"sessionIDLength"`
	// A second stream is an independent transport/security configuration. Never
	// silently drop it; it needs a separate, explicit client stream contract.
	DownloadSettings json.RawMessage `json:"downloadSettings,omitempty"`
}

func object(data []byte) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if len(bytes.TrimSpace(data)) == 0 || bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return map[string]json.RawMessage{}, nil
	}
	if json.Unmarshal(data, &m) != nil || m == nil {
		return nil, errors.New("invalid_xhttp_settings")
	}
	return m, nil
}
func decode(data []byte, target any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if d.Decode(target) != nil {
		return errors.New("invalid_xhttp_settings")
	}
	var more any
	if d.Decode(&more) != io.EOF {
		return errors.New("invalid_xhttp_settings")
	}
	return nil
}

// Split applies Xray's nested extra semantics: host/path/mode come from the
// outer settings; extra supplies the other fields. Remnawave Host extra is
// the client override, replacing the profile's extra object when specified.
func Split(profile, hostExtra json.RawMessage) (map[string]json.RawMessage, json.RawMessage, error) {
	base, err := object(profile)
	if err != nil {
		return nil, nil, err
	}
	extra, hasExtra := base["extra"]
	if len(bytes.TrimSpace(hostExtra)) > 0 && string(hostExtra) != "null" && string(hostExtra) != "{}" {
		extra = hostExtra
		hasExtra = true
	}
	options := map[string]json.RawMessage{}
	if hasExtra {
		options, err = object(extra)
		if err != nil {
			return nil, nil, err
		}
		delete(base, "headers")
		if h, ok := options["headers"]; ok {
			base["headers"] = h
		}
	} else {
		for k, v := range base {
			if k != "host" && k != "path" && k != "mode" && k != "headers" {
				options[k] = v
			}
		}
	}
	delete(base, "extra")
	for _, k := range []string{"host", "path", "mode", "headers"} {
		delete(options, k)
	}
	raw, _ := json.Marshal(options)
	return base, raw, nil
}
func Parse(raw json.RawMessage, mode string) (Options, error) {
	var o Options
	if len(raw) > 0 && string(raw) != "null" {
		if len(raw) > 128*1024 || decode(raw, &o) != nil {
			return o, errors.New("invalid_xhttp_settings")
		}
	}
	if len(o.DownloadSettings) > 0 && string(o.DownloadSettings) != "null" {
		return o, errors.New("xhttp_download_settings_not_supported")
	}
	if mode == "" {
		mode = "auto"
	}
	allowed := func(s string, values ...string) bool {
		for _, v := range values {
			if s == v {
				return true
			}
		}
		return false
	}
	if !allowed(mode, "auto", "packet-up", "stream-up", "stream-one") {
		return o, errors.New("invalid_xhttp_settings")
	}
	for _, r := range []Range{o.XPaddingBytes, o.ScMaxEachPostBytes, o.ScMinPostsIntervalMs, o.ScStreamUpServerSecs, o.UplinkChunkSize, o.SessionIDLength, o.Xmux.MaxConcurrency, o.Xmux.MaxConnections, o.Xmux.CMaxReuseTimes, o.Xmux.HMaxRequestTimes, o.Xmux.HMaxReusableSecs} {
		if r.From < 0 || r.To < r.From {
			return o, errors.New("invalid_xhttp_range")
		}
	}
	if o.XPaddingBytes != (Range{}) && o.XPaddingBytes.From <= 0 {
		return o, errors.New("invalid_xhttp_settings")
	}
	if o.ServerMaxHeaderBytes < 0 || o.ScMaxBufferedPosts < 0 {
		return o, errors.New("invalid_xhttp_settings")
	}
	if o.XPaddingKey == "" {
		o.XPaddingKey = "x_padding"
	}
	if o.XPaddingHeader == "" {
		o.XPaddingHeader = "X-Padding"
	}
	if o.XPaddingPlacement == "" {
		o.XPaddingPlacement = "queryInHeader"
	}
	if !allowed(o.XPaddingPlacement, "cookie", "header", "query", "queryInHeader") {
		return o, errors.New("invalid_xhttp_settings")
	}
	if o.XPaddingMethod == "" {
		o.XPaddingMethod = "repeat-x"
	}
	if !allowed(o.XPaddingMethod, "repeat-x", "tokenish") {
		return o, errors.New("invalid_xhttp_settings")
	}
	if o.UplinkDataPlacement == "" {
		o.UplinkDataPlacement = "auto"
	}
	if !allowed(o.UplinkDataPlacement, "auto", "body", "cookie", "header") {
		return o, errors.New("invalid_xhttp_settings")
	}
	if (o.UplinkDataPlacement == "cookie" || o.UplinkDataPlacement == "header") && mode != "packet-up" {
		return o, errors.New("invalid_xhttp_settings")
	}
	o.UplinkHTTPMethod = strings.ToUpper(o.UplinkHTTPMethod)
	if o.UplinkHTTPMethod == "" {
		o.UplinkHTTPMethod = "POST"
	}
	if o.UplinkHTTPMethod == "GET" && mode != "packet-up" {
		return o, errors.New("invalid_xhttp_settings")
	}
	if strings.ContainsAny(o.UplinkHTTPMethod, " \r\n\x00") {
		return o, errors.New("invalid_xhttp_settings")
	}
	for _, placement := range []*string{&o.SessionIDPlacement, &o.SeqPlacement} {
		if *placement == "" {
			*placement = "path"
		}
		if !allowed(*placement, "path", "cookie", "header", "query") {
			return o, errors.New("invalid_xhttp_settings")
		}
	}
	if o.SessionIDKey == "" && o.SessionIDPlacement != "path" {
		o.SessionIDKey = "x_session"
		if o.SessionIDPlacement == "header" {
			o.SessionIDKey = "X-Session"
		}
	}
	if o.SeqKey == "" && o.SeqPlacement != "path" {
		o.SeqKey = "x_seq"
		if o.SeqPlacement == "header" {
			o.SeqKey = "X-Seq"
		}
	}
	if o.UplinkDataKey == "" {
		switch o.UplinkDataPlacement {
		case "cookie":
			o.UplinkDataKey = "x_data"
		case "auto", "header":
			o.UplinkDataKey = "X-Data"
		}
	}
	tables := map[string]string{"ALPHABET": "ABCDEFGHIJKLMNOPQRSTUVWXYZ", "Alphabet": "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz", "BASE36": "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ", "Base62": "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz", "HEX": "0123456789ABCDEF", "alphabet": "abcdefghijklmnopqrstuvwxyz", "base36": "0123456789abcdefghijklmnopqrstuvwxyz", "hex": "0123456789abcdef", "number": "0123456789"}
	if v, ok := tables[o.SessionIDTable]; ok {
		o.SessionIDTable = v
	}
	if o.SessionIDTable != "" {
		// A logarithmic check avoids allocating huge big.Int values for hostile ranges.
		if len(o.SessionIDTable) < 2 || o.SessionIDLength.From <= 0 || o.SessionIDLength.To > 4096 {
			return o, errors.New("invalid_xhttp_session_id")
		}
		room := float64(0)
		term := math.Pow(float64(len(o.SessionIDTable)), float64(o.SessionIDLength.From))
		for k := o.SessionIDLength.From; k <= o.SessionIDLength.To; k++ {
			room += term
			if room >= 2147483648 {
				break
			}
			term *= float64(len(o.SessionIDTable))
		}
		if room < 2147483648 {
			return o, errors.New("invalid_xhttp_session_id")
		}
		for _, b := range []byte(o.SessionIDTable) {
			if b >= 128 {
				return o, errors.New("invalid_xhttp_session_id")
			}
		}
	}
	for _, value := range []string{o.XPaddingKey, o.XPaddingHeader, o.SessionIDKey, o.SeqKey, o.UplinkDataKey} {
		if strings.ContainsAny(value, "\x00\r\n") {
			return o, errors.New("invalid_xhttp_settings")
		}
	}
	if o.Xmux.MaxConnections.To > 0 && o.Xmux.MaxConcurrency.To > 0 {
		return o, errors.New("invalid_xhttp_settings")
	}
	if o.Xmux == (Xmux{}) {
		o.Xmux.MaxConnections = Range{6, 6}
		o.Xmux.HMaxRequestTimes = Range{600, 900}
		o.Xmux.HMaxReusableSecs = Range{1800, 3000}
	}
	return o, nil
}
