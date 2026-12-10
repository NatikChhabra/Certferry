# Final boottop asset set (locked 10 Dec 2026; 10 Dec fix: in the lockup the lock's band sits on the word's waterline). Writes the SVGs to docs/brand/. Needs shapely.
import os, sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import gen7
from gen6 import lock, path, box, WH, OX, OXL, BG
from shapely import affinity
OUT = os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."); os.makedirs(OUT, exist_ok=True)
WL = 170
g, ww = gen7.build(S=21, H=17, W=99)
body, sh, (t, b) = lock()
lwl = t + (b - t) * 0.58
def W(name, s): open(f"{OUT}/{name}", "w").write(s)
def halves(geom, wl, x0=-500, x1=2000):
    return geom.intersection(box(x0, -500, x1, wl)), geom.intersection(box(x0, wl, x1, 900))
# wordmark
wu, wd = halves(g, WL)
vb_w = f'viewBox="-4 {gen7.AT-4} {ww+8} {gen7.DB-gen7.AT+8}"'
def wordsvg(top, bot): return f'<svg xmlns="http://www.w3.org/2000/svg" {vb_w}><path d="{path(wu)}" fill="{top}"/><path d="{path(wd)}" fill="{bot}"/></svg>'
W("wordmark.svg", wordsvg(WH, OXL)); W("wordmark-light.svg", wordsvg(BG, OX)); W("wordmark-mono.svg", wordsvg("currentColor", "currentColor"))
# icon (lock), geometry spans x -75..75, y 22..214
lu, ld = halves(body, lwl)
def lockpaths(top, bot, dx=0, dy=0, s=1.0, wl=None):
    lu, ld = halves(body, lwl if wl is None else wl)
    tf = lambda geo: affinity.translate(affinity.scale(geo, s, s, origin=(0, 0)), dx, dy)
    return f'<path d="{path(tf(sh))}" fill="{top}"/><path d="{path(tf(lu))}" fill="{top}"/><path d="{path(tf(ld))}" fill="{bot}"/>'
ivb = 'viewBox="-80 18 160 200"'
W("icon.svg", f'<svg xmlns="http://www.w3.org/2000/svg" {ivb}>{lockpaths(WH, OXL)}</svg>')
W("icon-light.svg", f'<svg xmlns="http://www.w3.org/2000/svg" {ivb}>{lockpaths(BG, OX)}</svg>')
W("icon-mono.svg", f'<svg xmlns="http://www.w3.org/2000/svg" {ivb}>{lockpaths("currentColor", "currentColor")}</svg>')
# app tile and avatar: lock centred in a hull-black square, safe inside a circle crop
W("icon-tile.svg", f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512"><rect width="512" height="512" fill="{BG}"/>{lockpaths(WH, OXL, dx=256, dy=256-118*1.55, s=1.55)}</svg>')
W("avatar.svg", f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512"><rect width="512" height="512" fill="{BG}"/>{lockpaths(WH, OXL, dx=256, dy=256-118*1.3, s=1.3)}</svg>')
# lockup: icon from ascender to baseline, gap 44 units
s = (gen7.BL - gen7.AT) / (214 - 22)
ix = 75 * s; dy = gen7.AT - 22 * s
gx = ix * 2 + 44
def lockup(top, bot):
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="-4 {gen7.AT-4} {gx+ww+8} {gen7.DB-gen7.AT+8}">'
            f'{lockpaths(top, bot, dx=ix, dy=dy, s=s, wl=(WL - dy) / s)}<g transform="translate({gx} 0)"><path d="{path(wu)}" fill="{top}"/><path d="{path(wd)}" fill="{bot}"/></g></svg>')
W("lockup.svg", lockup(WH, OXL)); W("lockup-light.svg", lockup(BG, OX)); W("lockup-mono.svg", lockup("currentColor", "currentColor"))
print("ok")
