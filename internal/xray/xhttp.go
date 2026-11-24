package xray

import (
	"errors"
	"github.com/Rowolfs/routing-node-agent/internal/model"
	"github.com/Rowolfs/routing-node-agent/internal/xhttp"
	pb "github.com/Rowolfs/routing-node-agent/internal/xraypb"
	"strings"
)

func buildXHTTP(s *model.XHTTP) (*pb.XHTTP, error) {
	o, err := xhttp.Parse(s.Extra, s.Mode)
	if err != nil {
		return nil, err
	}
	for k, v := range s.Headers {
		if strings.EqualFold(k, "host") || strings.ContainsAny(k+v, "\r\n\x00") {
			return nil, errors.New("invalid_xhttp_headers")
		}
	}
	r := func(x xhttp.Range) *pb.RangeConfig { return &pb.RangeConfig{From: x.From, To: x.To} }
	return &pb.XHTTP{
		Host: s.Host, Path: s.Path, Mode: s.Mode, Headers: s.Headers,
		XPaddingBytes: r(o.XPaddingBytes), NoGRPCHeader: o.NoGRPCHeader, NoSSEHeader: o.NoSSEHeader,
		ScMaxEachPostBytes: r(o.ScMaxEachPostBytes), ScMinPostsIntervalMs: r(o.ScMinPostsIntervalMs), ScMaxBufferedPosts: o.ScMaxBufferedPosts, ScStreamUpServerSecs: r(o.ScStreamUpServerSecs),
		Xmux:             &pb.XmuxConfig{MaxConcurrency: r(o.Xmux.MaxConcurrency), MaxConnections: r(o.Xmux.MaxConnections), CMaxReuseTimes: r(o.Xmux.CMaxReuseTimes), HMaxRequestTimes: r(o.Xmux.HMaxRequestTimes), HMaxReusableSecs: r(o.Xmux.HMaxReusableSecs), HKeepAlivePeriod: o.Xmux.HKeepAlivePeriod},
		XPaddingObfsMode: o.XPaddingObfsMode, XPaddingKey: o.XPaddingKey, XPaddingHeader: o.XPaddingHeader, XPaddingPlacement: o.XPaddingPlacement, XPaddingMethod: o.XPaddingMethod, UplinkHTTPMethod: o.UplinkHTTPMethod,
		SessionIDPlacement: o.SessionIDPlacement, SessionIDKey: o.SessionIDKey, SeqPlacement: o.SeqPlacement, SeqKey: o.SeqKey, UplinkDataPlacement: o.UplinkDataPlacement, UplinkDataKey: o.UplinkDataKey, UplinkChunkSize: r(o.UplinkChunkSize), ServerMaxHeaderBytes: o.ServerMaxHeaderBytes, SessionIDTable: o.SessionIDTable, SessionIDLength: r(o.SessionIDLength),
	}, nil
}
