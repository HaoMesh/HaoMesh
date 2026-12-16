package protocol

func init() {
	registerCodec(&Codec{
		Protocol:   "socks5",
		Schemes:    []string{"socks5", "socks", "socks5h"},
		ClashTypes: []string{"socks5"},
		Parse: func(raw, _ string) (*Node, string, error) {
			return parseSimple(raw, "socks5", 1080)
		},
		Render:        func(n *Node) (string, error) { return renderSimple(n), nil },
		ParseClash:    parseClashSOCKS5,
		RenderClash:   renderClashSOCKS5,
		SingBoxType:   "socks",
		SingBoxTypes:  []string{"socks"},
		ParseSingBox:  parseSingBoxSOCKS5,
		RenderSingBox: renderSingBoxSOCKS5,
		V2RayTypes:    []string{"socks"},
		ParseV2Ray:    parseV2RaySOCKS,
	})
}
