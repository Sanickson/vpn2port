// Package netstack это свой TCP/IP-стек процесса (gVisor) поверх VPN: системные интерфейсы
// и маршруты не трогаются.
package netstack

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"

	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
)

const nic = 1

// Net реализует Read/Write, которых движок L2TP ждёт от TUN. Адрес назначается после IPCP (Up).
type Net struct {
	stack  *stack.Stack
	link   *channel.Endpoint
	ctx    context.Context
	cancel context.CancelFunc
	dns    []netip.Addr
}

func New(mtu int) (*Net, error) {
	s := stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol},
	})
	sack := tcpip.TCPSACKEnabled(true)
	s.SetTransportProtocolOption(tcp.ProtocolNumber, &sack)
	link := channel.New(512, uint32(mtu), "")
	if err := s.CreateNIC(nic, link); err != nil {
		return nil, fmt.Errorf("netstack: %s", err)
	}
	s.SetRouteTable([]tcpip.Route{{Destination: header.IPv4EmptySubnet, NIC: nic}})
	ctx, cancel := context.WithCancel(context.Background())
	return &Net{stack: s, link: link, ctx: ctx, cancel: cancel}, nil
}

// Up назначает выданные сервером адрес и DNS.
func (n *Net) Up(addr netip.Addr, dns []netip.Addr) error {
	n.dns = dns
	a := tcpip.ProtocolAddress{
		Protocol:          ipv4.ProtocolNumber,
		AddressWithPrefix: tcpip.AddrFrom4(addr.As4()).WithPrefix(),
	}
	if err := n.stack.AddProtocolAddress(nic, a, stack.AddressProperties{}); err != nil {
		return fmt.Errorf("netstack: %s", err)
	}
	return nil
}

// Read отдаёт очередной исходящий IP-пакет стека.
func (n *Net) Read(p []byte) (int, error) {
	pkt := n.link.ReadContext(n.ctx)
	if pkt == nil {
		return 0, io.EOF
	}
	defer pkt.DecRef()
	v := pkt.ToView()
	defer v.Release()
	return copy(p, v.AsSlice()), nil
}

// Write принимает входящий IP-пакет из VPN.
func (n *Net) Write(p []byte) (int, error) {
	if len(p) == 0 || p[0]>>4 != 4 {
		return len(p), nil
	}
	pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(append([]byte(nil), p...))})
	defer pkt.DecRef()
	n.link.InjectInbound(ipv4.ProtocolNumber, pkt)
	return len(p), nil
}

func (n *Net) Close() {
	n.cancel()
	n.link.Close()
	n.stack.Close()
}

func full(ip netip.Addr, port uint16) tcpip.FullAddress {
	return tcpip.FullAddress{NIC: nic, Addr: tcpip.AddrFrom4(ip.As4()), Port: port}
}

// Dial открывает TCP-соединение внутри VPN. Имя разрешается DNS-сервером VPN: системный
// резолвер не спрашивается, чтобы внутренние имена не уходили наружу.
func (n *Net) Dial(ctx context.Context, host string, port uint16) (net.Conn, error) {
	ip, err := netip.ParseAddr(host)
	if err != nil {
		if ip, err = n.lookup(ctx, host); err != nil {
			return nil, err
		}
	}
	if !ip.Unmap().Is4() {
		return nil, errors.New("только IPv4: " + host)
	}
	return gonet.DialContextTCP(ctx, n.stack, full(ip.Unmap(), port), ipv4.ProtocolNumber)
}

func (n *Net) lookup(ctx context.Context, host string) (netip.Addr, error) {
	if len(n.dns) == 0 {
		return netip.Addr{}, errors.New("сервер VPN не выдал DNS, имя не разрешить: " + host)
	}
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		server := n.dns[0]
		_, p, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		port, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return nil, err
		}
		a := full(server, uint16(port))
		if network == "tcp" || network == "tcp4" {
			return gonet.DialContextTCP(ctx, n.stack, a, ipv4.ProtocolNumber)
		}
		return gonet.DialUDP(n.stack, nil, &a, ipv4.ProtocolNumber)
	}}
	ips, err := r.LookupNetIP(ctx, "ip4", host)
	if err != nil {
		return netip.Addr{}, err
	}
	return ips[0], nil
}
