# boottop shared geometry: rounded-rect helper, SVG path writer, colours and the hull-section padlock.
import math, sys
from shapely.geometry import Polygon, box
from shapely.ops import unary_union
from shapely import affinity
HULL, OX, WH, BG = "#2b3338", "#a43d2a", "#f2efe8", "#14181b"
OXL = "#b8442f"  # red oxide lifted for dark grounds: 3.3:1 on hull black (plain oxide is 2.8:1)
def arc(cx, cy, r, a0, a1, n=20):
    return [(cx + r*math.cos(math.radians(a0+(a1-a0)*i/n)), cy + r*math.sin(math.radians(a0+(a1-a0)*i/n))) for i in range(n+1)]
def rr(x0, y0, x1, y1, tl=0, tr=0, br=0, bl=0):
    p = []
    p += arc(x0+tl, y0+tl, tl, 180, 270) if tl else [(x0, y0)]
    p += arc(x1-tr, y0+tr, tr, 270, 360) if tr else [(x1, y0)]
    p += arc(x1-br, y1-br, br, 0, 90) if br else [(x1, y1)]
    p += arc(x0+bl, y1-bl, bl, 90, 180) if bl else [(x0, y1)]
    return Polygon(p)
XT, BL, AT, DB = 100, 200, 30, 268
S, H, W, R = 30, 24, 104, 46
def bowl(x, left_sq=False):
    o = rr(x, XT, x+W, BL, 6, 6, R, 0 if left_sq else R)
    c = rr(x+S, XT+H, x+W-S, BL-H, 2, 2, R-S+4, 0 if left_sq else R-S+4)
    return o, c
def g_o(x):
    o, c = bowl(x); return o.difference(c), W
def g_b(x):
    o, c = bowl(x, True); return unary_union([o, box(x, AT, x+S, BL)]).difference(c), W
def g_p(x):
    o, c = bowl(x, True); return unary_union([o, box(x, XT, x+S, DB)]).difference(c), W
def t_body(x):
    stem = unary_union([box(x, 40, x+S, BL), box(x, BL-H, x+S+28, BL)])
    stem = stem.intersection(rr(x, 40, x+S+28, BL, 0, 0, 3, 40))
    cut = Polygon([(x-1, 39), (x+S+1, 39), (x+S+1, 46), (x-1, 60)])  # raked top, like a stem post
    return stem.difference(cut)
def word(track=14):
    parts, x = [], 0
    for g in (g_b, g_o, g_o):
        s, w = g(x); parts.append(s); x += w + track
    t1 = x + 20 + 4; t2 = t1 + S + 28 + track
    parts += [t_body(t1), t_body(t2), box(t1-20, XT, t2+S+20, XT+H)]
    x = t2 + S + 28 + track + 2
    s, w = g_o(x); parts.append(s); x += w + track
    s, w = g_p(x); parts.append(s); x += w
    return unary_union(parts), x
def path(geom):
    d = []
    gs = getattr(geom, "geoms", [geom])
    for g in gs:
        for ring in [g.exterior, *g.interiors]:
            pts = list(ring.coords)
            d.append("M" + " L".join(f"{a:.1f} {b:.1f}" for a, b in pts) + "Z")
    return " ".join(d)
WL, BAND = 160, 9
def split_svg(geom, x0, y0, x1, y1, top=WH, bot=OX, band=BAND, wl=WL):
    up = geom.intersection(box(x0-50, y0-50, x1+50, wl-band/2))
    dn = geom.intersection(box(x0-50, wl+band/2, x1+50, y1+50))
    return f'<path d="{path(up)}" fill="{top}"/><path d="{path(dn)}" fill="{bot}"/>'
def lock(cx=0):
    # padlock whose body is a midship hull section, waterline band painted across it
    bw, top, bot = 150, 96, 214
    body = rr(cx-bw/2, top, cx+bw/2, bot, 8, 8, 58, 58)
    sh_o = rr(cx-50, 22, cx+50, top+20, 14, 14, 0, 0)
    sh_i = rr(cx-50+19, 41, cx+50-19, top+20, 3, 3, 0, 0)
    shackle = sh_o.difference(sh_i).difference(box(cx-200, top, cx+200, top+30))
    return body, shackle, (top, bot)
