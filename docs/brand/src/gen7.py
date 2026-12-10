# boottop v7 wordmark: refined custom lettering, mid weight, hull cues as subtle cuts, dipped at the waterline.
import sys; sys.path.insert(0, __import__("os").path.dirname(__file__))
from gen6 import rr, path, box, unary_union, Polygon, WH, OX, BG
XT, BL, AT, DB = 100, 200, 26, 266
def build(S=19, H=16, W=98, RB=40, RT=12, TR=10):
    def bowl(x, sq=False):
        o = rr(x, XT, x+W, BL, 0 if sq else RT, RT, RB, 0 if sq else RB)
        c = rr(x+S, XT+H, x+W-S, BL-H, max(RT-S+6, 3) if not sq else 0, max(RT-S+6, 3), RB-S+2, 0 if sq else RB-S+2)
        return o, c
    def g_o(x): o, c = bowl(x); return o.difference(c), W
    def g_b(x): o, c = bowl(x, True); return unary_union([o, box(x, AT, x+S, BL)]).difference(c), W
    def g_p(x): o, c = bowl(x, True); return unary_union([o, box(x, XT, x+S, DB)]).difference(c), W
    def g_t(x):
        # stem with a raked head, crossbar, and a foot that turns right with the bilge radius
        ft = 30
        outer = rr(x, 46, x+S+ft, BL, 0, 0, 0, 30)
        inner = rr(x+S, 40, x+S+ft+5, BL-H+1, 0, 0, 0, 30-S if 30-S > 2 else 2)
        stem = outer.difference(inner)
        stem = stem.difference(Polygon([(x-1, 45), (x+S+1, 45), (x+S+1, 46), (x-1, 46+TR)]))
        bar = box(x-17, XT, x+S+28, XT+H)
        return unary_union([stem, bar]), S+28
    # optical spacing: sidebearing pairs tuned by shape
    seq = [(g_b, 0), (g_o, 15), (g_o, 13), (g_t, 17+17), (g_t, 4+17), (g_o, 8), (g_p, 13)]
    parts, x = [], 0
    for g, gap in seq:
        x += gap; s, w = g(x); parts.append(s); x += w
    return unary_union(parts), x
def svg(g, w, top=WH, wl=158, name="word"):
    up = g.intersection(box(-50, 0, w+50, wl)); dn = g.intersection(box(-50, wl, w+50, 400))
    open(f"{name}.svg", "w").write(f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="-6 {AT-6} {w+12} {DB-AT+12}"><path d="{path(up)}" fill="{top}"/><path d="{path(dn)}" fill="{OX}"/></svg>')
