package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/fatih/color"
	"github.com/olekukonko/tablewriter"
	"github.com/olekukonko/tablewriter/tw"
	"github.com/vishvananda/netlink"
)

type InterfaceInfo struct {
	Name string
	MAC  string
	IPv4 []string
	IPv6 []string
}

type JSONInterface struct {
	Name   string      `json:"name"`
	Index  int         `json:"index"`
	Up     bool        `json:"up"`
	MTU    int         `json:"mtu"`
	MAC    string      `json:"mac"`
	IPv4   []string    `json:"ipv4"`
	IPv6   []string    `json:"ipv6"`
	Routes []JSONRoute `json:"routes,omitempty"`
}

type JSONRoute struct {
	Destination string `json:"destination"`
	Gateway     string `json:"gateway"`
	Source      string `json:"source"`
	Metric      int    `json:"metric"`
	Family      string `json:"family"` // ipv4 | ipv6
	Default     bool   `json:"default"`
	Best        bool   `json:"best"`
}

func routeFamily(r netlink.Route) string {
	if r.Dst != nil {
		if r.Dst.IP.To4() != nil {
			return "ipv4"
		}
		return "ipv6"
	}

	if r.Gw != nil {
		if r.Gw.To4() != nil {
			return "ipv4"
		}
		return "ipv6"
	}
	if r.Src != nil {
		if r.Src.To4() != nil {
			return "ipv4"
		}
		return "ipv6"
	}

	return "unknown"
}

func routeToJSON(r netlink.Route, family string, isDefault, isBest bool) JSONRoute {
	dst := "default"
	if r.Dst != nil {
		dst = r.Dst.String()
	} else {
	}

	gw := "direct"
	if r.Gw != nil && r.Scope == netlink.SCOPE_UNIVERSE {
		gw = r.Gw.String()
	}

	src := "auto"
	if r.Src != nil {
		src = r.Src.String()
	}

	metric := 0
	if r.Priority > 0 {
		metric = r.Priority
	}

	return JSONRoute{
		Destination: dst,
		Gateway:     gw,
		Source:      src,
		Metric:      metric,
		Family:      family,
		Default:     isDefault,
		Best:        isBest,
	}
}

func collectJSONView() ([]JSONInterface, error) {
	routes, err := fetchRoutes()
	if err != nil {
		return nil, err
	}

	routesByLink := groupRoutesByLink(routes)

	links, err := netlink.LinkList()
	if err != nil {
		return nil, err
	}

	var out []JSONInterface

	for _, link := range links {
		attrs := link.Attrs()
		info := buildInterfaceInfo(link)

		jif := JSONInterface{
			Name:  info.Name,
			Index: attrs.Index,
			Up:    attrs.Flags&net.FlagUp != 0,
			MTU:   attrs.MTU,
			MAC:   info.MAC,
			IPv4:  info.IPv4,
			IPv6:  info.IPv6,
		}

		rs := routesByLink[attrs.Index]
		bestByFamily := selectBestMetricRoutesByFamily(rs)

		for i, r := range rs {
			fam := routeFamily(r)

			isBest := false
			if idx, ok := bestByFamily[fam]; ok && idx == i {
				isBest = true
			}

			jif.Routes = append(
				jif.Routes,
				routeToJSON(
					r,
					fam,
					isDefaultRoute(r),
					isBest,
				),
			)
		}

		out = append(out, jif)
	}

	return out, nil
}

func renderJSON(w io.Writer) error {
	data, err := collectJSONView()
	if err != nil {
		return err
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(data)
}

func fetchRoutes() ([]netlink.Route, error) {
	var allRoutes []netlink.Route

	routesV4, errV4 := netlink.RouteList(nil, netlink.FAMILY_V4)
	if errV4 == nil {
		allRoutes = append(allRoutes, routesV4...)
	}
	routesV6, errV6 := netlink.RouteList(nil, netlink.FAMILY_V6)
	if errV6 == nil {
		allRoutes = append(allRoutes, routesV6...)
	}

	if errV4 != nil && errV6 != nil {
		return nil, fmt.Errorf("cannot fetch IPv4 nor IPv6 routes")
	}
	return allRoutes, nil
}

func groupRoutesByLink(routes []netlink.Route) map[int][]netlink.Route {
	routesByLink := make(map[int][]netlink.Route)
	for _, route := range routes {
		routesByLink[route.LinkIndex] = append(routesByLink[route.LinkIndex], route)
	}
	return routesByLink
}

func buildInterfaceInfo(link netlink.Link) InterfaceInfo {
	attrs := link.Attrs()

	info := InterfaceInfo{
		Name: attrs.Name,
		MAC:  " - ",
	}

	if attrs.HardwareAddr != nil {
		info.MAC = attrs.HardwareAddr.String()
	}

	addrs, err := netlink.AddrList(link, netlink.FAMILY_ALL)
	if err != nil {
		return info
	}

	for _, a := range addrs {
		if a.IPNet == nil {
			continue
		}

		if a.IPNet.IP.To4() != nil {
			info.IPv4 = append(info.IPv4, a.IPNet.String())
		} else {
			info.IPv6 = append(info.IPv6, a.IPNet.String())
		}
	}
	return info
}

func selectBestMetricRoutesByFamily(rs []netlink.Route) map[string]int {
	best := make(map[string]int)
	bestMetric := make(map[string]int)

	for i, r := range rs {
		fam := routeFamily(r)
		if fam == "unknown" {
			continue
		}

		m := r.Priority
		if _, ok := best[fam]; !ok || m < bestMetric[fam] {
			best[fam] = i
			bestMetric[fam] = m
		}
	}

	return best
}

func isDefaultRoute(r netlink.Route) bool {
	if r.Dst == nil {
		return true
	}
	dst := r.Dst.String()
	return dst == "0.0.0.0/0" || dst == "::/0"
}

func newRoutesTable(w io.Writer) *tablewriter.Table {
	return tablewriter.NewTable(
		w,
		tablewriter.WithConfig(tablewriter.Config{
			Row: tw.CellConfig{
				Padding: tw.CellPadding{
					PerColumn: []tw.Padding{
						{Left: " ", Right: " "}, // DESTINATION
						{Left: " ", Right: " "}, // GATEWAY
						{Left: " ", Right: " "}, // SOURCE
						{Left: " ", Right: " "}, // METRIC
						{Left: " ", Right: " "}, // STATUS
					},
				},
				Alignment: tw.CellAlignment{
					PerColumn: []tw.Align{
						tw.AlignLeft,  // DESTINATION
						tw.AlignLeft,  // GATEWAY
						tw.AlignLeft,  // SOURCE
						tw.AlignRight, // METRIC
						tw.AlignLeft,  // STATUS
					},
				},
			},
		}),
	)
}

func formatRoute(r netlink.Route) (dst, gw, src, metric string) {
	dst = "default"
	if r.Dst != nil {
		dst = r.Dst.String()
	}

	gw = "direct"
	if r.Gw != nil && r.Scope == netlink.SCOPE_UNIVERSE {
		gw = r.Gw.String()
	}

	src = "auto"
	if r.Src != nil {
		src = r.Src.String()
	}

	metric = "0"
	if r.Priority > 0 {
		metric = strconv.Itoa(r.Priority)
	}

	return
}

func listInterfacesByNetlink() {
	routes, err := fetchRoutes()
	if err != nil {
		log.Fatal(err)
	}

	routesByLink := groupRoutesByLink(routes)

	links, err := netlink.LinkList()
	if err != nil {
		log.Fatalf("Can't fetch interface list: %v", err)
	}

	ifacetable := tablewriter.NewWriter(os.Stdout)
	ifacetable.Header("INTERFACE", "INDEX", "UP", "MTU", "MAC", "IP4", "IP6")

	for _, link := range links {
		attrs := link.Attrs()
		info := buildInterfaceInfo(link)

		up := color.RedString("no")
		if attrs.Flags&net.FlagUp != 0 {
			up = color.GreenString("yes")
		}

		ipv4 := "-"
		ipv6 := "-"

		if len(info.IPv4) > 0 {
			ipv4 = strings.Join(info.IPv4, ", ")
		}
		if len(info.IPv6) > 0 {
			ipv6 = strings.Join(info.IPv6, ", ")
		}

		ifacetable.Append([]string{
			info.Name,
			strconv.Itoa(attrs.Index),
			up,
			strconv.Itoa(attrs.MTU),
			info.MAC,
			ipv4,
			ipv6,
		})
	}

	ifacetable.Render()

	for _, link := range links {
		attrs := link.Attrs()

		routesForLink, ok := routesByLink[attrs.Index]
		if !ok || len(routesForLink) == 0 {
			continue
		}

		fmt.Printf("\n── Routes: %s %s\n",
			attrs.Name,
			strings.Repeat("─", 50),
		)

		bestByFamily := selectBestMetricRoutesByFamily(routesForLink)

		rt := newRoutesTable(os.Stdout)
		rt.Header([]string{
			"DESTINATION",
			"GATEWAY",
			"SOURCE",
			"METRIC",
			"DEFAULT",
			"BEST",
		})

		for i, r := range routesForLink {
			dst, gw, src, metric := formatRoute(r)

			defaultStr := "-"
			if isDefaultRoute(r) {
				defaultStr = color.CyanString("yes")
			}

			bestStr := "-"
			fam := routeFamily(r)
			if idx, ok := bestByFamily[fam]; ok && idx == i {
				bestStr = color.GreenString("yes")
			}

			rt.Append([]string{
				dst,
				gw,
				src,
				metric,
				defaultStr,
				bestStr,
			})
		}

		rt.Render()
	}
}

var jsonOut bool

func main() {
	flag.BoolVar(&jsonOut, "json", false, "output as JSON")
	flag.Parse()

	if jsonOut {
		if err := renderJSON(os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}

	listInterfacesByNetlink()
}
