package xray

import (
	"context"
	pb "github.com/Rowolfs/routing-node-agent/internal/xraypb"
)

func (c *Client) TestRouting(ctx context.Context, in *pb.RouteContext) (*pb.RouteContext, error) {
	out := &pb.RouteContext{}
	err := c.invoke(ctx, "/xray.app.router.command.RoutingService/TestRoute", &pb.TestRouteRequest{RoutingContext: in}, out)
	return out, err
}
