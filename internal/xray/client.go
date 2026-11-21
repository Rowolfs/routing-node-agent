package xray

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/Rowolfs/routing-node-agent/internal/model"
	pb "github.com/Rowolfs/routing-node-agent/internal/xraypb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/backoff"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var tagPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,180}-BYR-[0-9a-f]{32}$`)

func OwnedTag(tag string) bool    { return tagPattern.MatchString(tag) }
func ValidUUID(value string) bool { return uuidPattern.MatchString(value) }
func typed(name string, message proto.Message) *pb.Typed {
	b, _ := proto.MarshalOptions{Deterministic: true}.Marshal(message)
	return &pb.Typed{Type: name, Value: b}
}
func Build(s model.Outbound) (*pb.Outbound, error) {
	if !OwnedTag(s.Tag) || !ValidUUID(s.UUID) || s.Port == 0 || s.Port > 65535 || s.Address == "" || strings.ContainsAny(s.Address, " /\\\x00\n\r") {
		return nil, errors.New("invalid_outbound")
	}
	if s.Flow != "" && s.Flow != "xtls-rprx-vision" && s.Flow != "xtls-rprx-vision-udp443" {
		return nil, errors.New("unsupported_flow")
	}
	if s.Transport != "tcp" && s.Transport != "xhttp" {
		return nil, errors.New("unsupported_transport")
	}
	if s.Transport == "xhttp" && s.Flow != "" {
		return nil, errors.New("xhttp_requires_empty_flow")
	}
	if !map[string]bool{"chrome": true, "firefox": true, "safari": true, "ios": true, "android": true, "edge": true, "random": true, "randomized": true}[s.Fingerprint] {
		return nil, errors.New("unsupported_fingerprint")
	}
	if strings.ContainsAny(s.ServerName, " /\\\x00\n\r") {
		return nil, errors.New("invalid_server_name")
	}
	addr := &pb.Address{}
	if ip := net.ParseIP(s.Address); ip != nil {
		if ip.To4() != nil {
			ip = ip.To4()
		}
		addr.Address = &pb.Address_Ip{Ip: ip}
	} else {
		addr.Address = &pb.Address_Domain{Domain: s.Address}
	}
	account := typed("xray.proxy.vless.Account", &pb.Account{Id: strings.ToLower(s.UUID), Flow: s.Flow, Encryption: "none"})
	proxy := typed("xray.proxy.vless.outbound.Config", &pb.VLESS{Vnext: &pb.Endpoint{Address: addr, Port: s.Port, User: &pb.User{Account: account}}})
	stream := &pb.Stream{ProtocolName: "tcp"}
	switch s.Security {
	case "tls":
		tls := &pb.TLS{ServerName: s.ServerName, NextProtocol: s.ALPN, Fingerprint: s.Fingerprint, VerifyPeerCertByName: s.CertNames}
		for _, pin := range s.CertPins {
			b, err := hex.DecodeString(strings.ReplaceAll(pin, ":", ""))
			if err != nil || len(b) != 32 {
				return nil, errors.New("invalid_certificate_pin")
			}
			tls.PinnedPeerCertSha256 = append(tls.PinnedPeerCertSha256, b)
		}
		stream.SecurityType = "xray.transport.internet.tls.Config"
		stream.SecuritySettings = []*pb.Typed{typed(stream.SecurityType, tls)}
	case "reality":
		key, err := base64.RawURLEncoding.DecodeString(s.PublicKey)
		if err != nil || len(key) != 32 {
			return nil, errors.New("invalid_reality_public_key")
		}
		short, err := hex.DecodeString(s.ShortID)
		if err != nil || len(short) > 8 {
			return nil, errors.New("invalid_reality_short_id")
		}
		short = append(short, make([]byte, 8-len(short))...)
		stream.SecurityType = "xray.transport.internet.reality.Config"
		stream.SecuritySettings = []*pb.Typed{typed(stream.SecurityType, &pb.Reality{Fingerprint: s.Fingerprint, ServerName: s.ServerName, PublicKey: key, ShortId: short, SpiderX: "/", SpiderY: make([]int64, 10)})}
	default:
		return nil, errors.New("unsupported_security")
	}
	if s.Transport == "xhttp" {
		if s.XHTTP == nil || !strings.HasPrefix(s.XHTTP.Path, "/") || !map[string]bool{"auto": true, "packet-up": true, "stream-up": true, "stream-one": true}[s.XHTTP.Mode] {
			return nil, errors.New("invalid_xhttp_settings")
		}
		stream.ProtocolName = "splithttp"
		stream.TransportSettings = []*pb.Transport{{ProtocolName: "splithttp", Settings: typed("xray.transport.internet.splithttp.Config", &pb.XHTTP{Host: s.XHTTP.Host, Path: s.XHTTP.Path, Mode: s.XHTTP.Mode, Headers: s.XHTTP.Headers})}}
	}
	return &pb.Outbound{Tag: s.Tag, SenderSettings: typed("xray.app.proxyman.SenderConfig", &pb.Sender{StreamSettings: stream}), ProxySettings: proxy}, nil
}
func Hash(outbound *pb.Outbound) string {
	b, _ := proto.MarshalOptions{Deterministic: true}.Marshal(outbound)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func SpecHash(spec model.Outbound) (string, error) {
	out, err := Build(spec)
	if err != nil {
		return "", err
	}
	return Hash(out), nil
}

type Client struct{ conn *grpc.ClientConn }

func New(credentialsFile string) (*Client, error) {
	return Dial(func(ctx context.Context) (net.Conn, error) {
		b, err := os.ReadFile(credentialsFile)
		if err != nil {
			return nil, errors.New("credentials_unavailable")
		}
		var c struct {
			Socket string `json:"grpc_socket"`
		}
		if json.Unmarshal(b, &c) != nil || c.Socket == "" || strings.ContainsRune(c.Socket, '\x00') {
			return nil, errors.New("invalid_grpc_socket")
		}
		return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "unix", "\x00"+strings.TrimPrefix(c.Socket, "@"))
	})
}
func Dial(dial func(context.Context) (net.Conn, error)) (*Client, error) {
	conn, err := grpc.NewClient("passthrough:///xray", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return dial(ctx) }), grpc.WithConnectParams(grpc.ConnectParams{Backoff: backoff.Config{BaseDelay: time.Second, Multiplier: 1.5, Jitter: 0.2, MaxDelay: 3 * time.Second}, MinConnectTimeout: 2 * time.Second}), grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(32*1024*1024)))
	if err != nil {
		return nil, err
	}
	return &Client{conn}, nil
}
func (c *Client) Close() error { return c.conn.Close() }
func (c *Client) invoke(ctx context.Context, method string, in, out proto.Message) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if err := c.conn.Invoke(ctx, method, in, out); err != nil {
		return status.Error(status.Code(err), "xray_rpc_failed")
	}
	return nil
}
func (c *Client) List(ctx context.Context) (map[string]string, error) {
	r := &pb.ListResponse{}
	if err := c.invoke(ctx, "/xray.app.proxyman.command.HandlerService/ListOutbounds", &pb.Empty{}, r); err != nil {
		return nil, err
	}
	tags := map[string]string{}
	for _, o := range r.Outbounds {
		tags[o.Tag] = Hash(o)
	}
	return tags, nil
}
func (c *Client) Add(ctx context.Context, s model.Outbound) error {
	o, err := Build(s)
	if err != nil {
		return err
	}
	return c.invoke(ctx, "/xray.app.proxyman.command.HandlerService/AddOutbound", &pb.AddRequest{Outbound: o}, &pb.Empty{})
}
func (c *Client) Remove(ctx context.Context, tag string) error {
	if !OwnedTag(tag) {
		return errors.New("unmanaged_tag")
	}
	return c.invoke(ctx, "/xray.app.proxyman.command.HandlerService/RemoveOutbound", &pb.RemoveRequest{Tag: tag}, &pb.Empty{})
}
func (c *Client) Uptime(ctx context.Context) (uint32, error) {
	r := &pb.Stats{}
	err := c.invoke(ctx, "/xray.app.stats.command.StatsService/GetSysStats", &pb.Empty{}, r)
	return r.Uptime, err
}
func (c *Client) Balancer(ctx context.Context, tag string) ([]string, string, error) {
	r := &pb.BalancerResponse{}
	err := c.invoke(ctx, "/xray.app.router.command.RoutingService/GetBalancerInfo", &pb.BalancerRequest{Tag: tag}, r)
	if err != nil {
		return nil, "", err
	}
	var tags []string
	for _, v := range r.GetBalancer().GetPrincipleTarget().GetTag() {
		if v != "" {
			tags = append(tags, v)
		}
	}
	return tags, r.GetBalancer().GetOverride().GetTarget(), nil
}
func (c *Client) Observation(ctx context.Context) (map[string]string, error) {
	r := &pb.ObservationResponse{}
	err := c.invoke(ctx, "/xray.core.app.observatory.command.ObservatoryService/GetOutboundStatus", &pb.Empty{}, r)
	if err != nil {
		return nil, err
	}
	health := map[string]string{}
	for _, s := range r.GetStatus().GetStatus() {
		if s.Alive {
			health[s.OutboundTag] = "up"
		} else {
			health[s.OutboundTag] = "down"
		}
	}
	return health, nil
}
func Code(err error) string {
	if err == nil {
		return ""
	}
	switch status.Code(err) {
	case codes.Unimplemented:
		return "rpc_unimplemented"
	case codes.Unavailable:
		return "xray_unavailable"
	case codes.DeadlineExceeded:
		return "xray_timeout"
	case codes.AlreadyExists:
		return "tag_exists"
	default:
		return "xray_operation_failed"
	}
}
