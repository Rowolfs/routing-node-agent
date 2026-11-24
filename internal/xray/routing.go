package xray

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	pb "github.com/Rowolfs/routing-node-agent/internal/xraypb"
	"google.golang.org/protobuf/proto"
	"regexp"
)

func InboundHash(v *pb.Inbound) string {
	b, _ := proto.MarshalOptions{Deterministic: true}.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func (c *Client) Inbounds(ctx context.Context) (map[string]string, error) {
	r := &pb.InboundList{}
	if err := c.invoke(ctx, "/xray.app.proxyman.command.HandlerService/ListInbounds", &pb.Empty{}, r); err != nil {
		return nil, err
	}
	result := map[string]string{}
	for _, v := range r.Inbounds {
		result[v.Tag] = InboundHash(v)
	}
	return result, nil
}
func (c *Client) AddInbound(ctx context.Context, in *pb.Inbound) error {
	return c.invoke(ctx, "/xray.app.proxyman.command.HandlerService/AddInbound", &pb.AddInboundRequest{Inbound: in}, &pb.Empty{})
}
func (c *Client) RemoveProbeInbound(ctx context.Context) error {
	return c.invoke(ctx, "/xray.app.proxyman.command.HandlerService/RemoveInbound", &pb.RemoveRequest{Tag: "BACKYARD_PROBE_SOCKS"}, &pb.Empty{})
}
func (c *Client) AddRaw(ctx context.Context, out *pb.Outbound) error {
	return c.invoke(ctx, "/xray.app.proxyman.command.HandlerService/AddOutbound", &pb.AddRequest{Outbound: out}, &pb.Empty{})
}
func (c *Client) ReplaceRouting(ctx context.Context, config *pb.Typed) error {
	return c.invoke(ctx, "/xray.app.router.command.RoutingService/AddRule", &pb.RouterChange{Config: config, ShouldAppend: false}, &pb.Empty{})
}
func (c *Client) Rules(ctx context.Context) ([]string, error) {
	r := &pb.RuleList{}
	if err := c.invoke(ctx, "/xray.app.router.command.RoutingService/ListRule", &pb.Empty{}, r); err != nil {
		return nil, err
	}
	tags := []string{}
	for _, rule := range r.Rules {
		tags = append(tags, rule.RuleTag)
	}
	return tags, nil
}
func (c *Client) SetOverride(ctx context.Context, tag, target string) error {
	return c.invoke(ctx, "/xray.app.router.command.RoutingService/OverrideBalancerTarget", &pb.SetOverride{BalancerTag: tag, Target: target}, &pb.Empty{})
}
func (c *Client) ProbeRoute(ctx context.Context) (string, error) {
	r := &pb.RouteContext{}
	err := c.invoke(ctx, "/xray.app.router.command.RoutingService/TestRoute", &pb.TestRouteRequest{RoutingContext: &pb.RouteContext{InboundTag: "BACKYARD_PROBE_SOCKS", Network: 2, TargetPort: 443, TargetDomain: "www.gstatic.com"}}, r)
	return r.OutboundTag, err
}

var fallbackTagPattern = regexp.MustCompile(`^BYR_FB_[0-9a-f]{24}$`)

func (c *Client) RemoveFallback(ctx context.Context, tag string) error {
	if !fallbackTagPattern.MatchString(tag) {
		return errors.New("invalid_fallback_tag")
	}
	return c.invoke(ctx, "/xray.app.proxyman.command.HandlerService/RemoveOutbound", &pb.RemoveRequest{Tag: tag}, &pb.Empty{})
}
