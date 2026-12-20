package videoingest

import (
	"fmt"
	"strings"
)

// The overlay is an explanatory model, never documentary plant footage. One
// object moves through one chamber into its berth; a second, clearly empty
// berth appears only at the existing verified causal pivot. The underlying
// independently granted live source and credit remain unchanged.
func compileNativeRouteApparatus(b, js *strings.Builder, d NativeRouteDiagram) {
	fmt.Fprintf(b, `<div id="shared-apparatus" class="clip" aria-label="装置模型示意" data-start="%s" data-duration="%s" data-track-index="46" data-layout-allow-overlap="true" style="left:142px;top:465px;width:436px;height:170px;z-index:23"><svg width="436" height="170" viewBox="0 0 436 170" font-family="Noto Sans CJK SC,sans-serif"><defs>
 <linearGradient id="ap-metal" x1="0" y1="0" x2="0" y2="1"><stop stop-color="#8A928A"/><stop offset=".37" stop-color="#364951"/><stop offset="1" stop-color="#13232B"/></linearGradient>
 <linearGradient id="ap-load" x1="0" y1="0" x2="1" y2="1"><stop stop-color="#F4D193"/><stop offset=".43" stop-color="#BE8A48"/><stop offset="1" stop-color="#87613B"/></linearGradient>
 <linearGradient id="ap-floor"><stop stop-color="#1A262D"/><stop offset=".52" stop-color="#49646B"/><stop offset="1" stop-color="#1B2930"/></linearGradient>
 </defs><rect x="1" y="1" width="434" height="166" rx="24" fill="#12232D" fill-opacity=".80" stroke="#6C8A92" stroke-width="2"/>
 <ellipse cx="218" cy="115" rx="193" ry="27" fill="#0E1820" opacity=".87"/>
 <path d="M35 99h365l22 24H13z" fill="url(#ap-floor)" stroke="#697F80"/>
 <path d="M13 123h409v12H13z" fill="#22343B" stroke="#4B6468"/>
 <path d="M78 108H354M87 114h263" fill="none" stroke="#829A99" stroke-opacity=".63" stroke-width="2"/>
 <path d="M22 97h64l11 23H25z" fill="#16232A" stroke="#A7B0A3" stroke-width="2"/>
 <path id="ap-empty" opacity="0" d="M323 96h65l19 24h-99z" fill="#15292F" stroke="#AFD8D9" stroke-width="3"/>
 <g id="ap-tray" opacity="1"><ellipse cx="171" cy="105" rx="36" ry="8" fill="#10181A"/><path d="M149 88h41l16 15h-74z" fill="url(#ap-load)" stroke="#EFD29F" stroke-width="3"/><path d="M139 100h59v11h-59z" fill="#664426"/><path d="M156 92h29l5 4h-40z" fill="#2C4246" stroke="#DEC387"/></g>
 <path d="M188 77l9-43h50l19 43h-16l-14-31h-30l-7 31z" fill="url(#ap-metal)" stroke="#C7D1C5" stroke-width="2"/>
 <path d="M189 77h9v30h-9zM250 77h14v30h-14z" fill="url(#ap-metal)" stroke="#798B8B"/>
 <path d="M212 51h20v27h-20zM204 77h36v12h-36z" fill="#405A60" stroke="#B2BEB3"/>
 <path id="ap-claw" d="M212 79v19h7m14-19v19h-7" fill="none" stroke="#DBE1D4" stroke-width="4"/>
 <text x="218" y="154" text-anchor="middle" font-size="23" font-weight="660" fill="#F3F9FA">装置模型示意</text>
 </svg></div>`, hfSeconds(d.Start), hfSeconds(d.End-d.Start))
	// Absolute output times are derived from already approved semantic beats,
	// not the archived comparison-film's raw offsets.
	at := d.Start + max(14, (d.Switch-d.Start)/6)
	travel := min(int64(45), (d.Switch-d.Start)/4)
	fmt.Fprintf(js, "tl.to('#ap-tray',{x:83,duration:%s,ease:'none'},%s);tl.to('#ap-tray',{x:-116,duration:%s,ease:'none'},%s);",
		hfSeconds(travel), gsapFrameTime(at), hfSeconds(travel), gsapFrameTime(at+travel+6))
	fmt.Fprintf(js, "tl.set('#ap-empty',{opacity:1},%s);tl.to('#ap-claw',{x:126,duration:%s,ease:'power2.out'},%s);tl.to('#ap-claw',{x:0,duration:%s,ease:'power2.inOut'},%s);",
		gsapFrameTime(d.Switch), hfSeconds(14), gsapFrameTime(d.Switch), hfSeconds(18), gsapFrameTime(d.Switch+20))
}
