"""Scoped document-sequence adapter. No browser, script, model or remote access."""
from datetime import date, datetime
from html.parser import HTMLParser
from io import BytesIO
import re
import subprocess
from urllib.parse import urlparse
from xml.etree import ElementTree

from PIL import Image, ImageColor, ImageDraw, ImageOps

from replay_relation import W, H, CAPTION_TOP, bounded_box, ease, label, mix
from replay_relation_contract import interval, keys, parse, read_candidate, require, sha, short_text
from select_document_evidence import select, verified_catalog

OP = "evidence_inset_swap"
INK = "#182b36"
ACTIVE = "#9e4329"


def validate(payload):
    keys(payload, "schema status condition action evidence")
    require(payload["schema"] == "learn-replay/v1" and payload["status"] == "candidate" and
            type(payload["evidence"]) is dict and payload["evidence"], "not a documented candidate")
    c, a = payload["condition"], payload["action"]
    keys(c, "relations min_assets require_same_object")
    require(c["relations"] == ["evidence_sequence"] and type(c["min_assets"]) is int and
            c["min_assets"] == 2 and c["require_same_object"] is True, "unknown sequence condition")
    keys(a, "op preserve preserve_box box background border border_pct dwell_sec swap_sec")
    require(a["op"] == OP and a["preserve"] in ("opaque_context", "narrator_inset"),
            "unknown evidence operator")
    live = a["preserve"] == "narrator_inset"
    if live:
        e = payload["evidence"]
        require(e.get("mechanism") == "measured_rectangular_foreground_co_preservation" and
                type(e.get("training_tracks")) is int and e["training_tracks"] >= 2 and
                type(e.get("matched_lower_swaps")) is int and e["matched_lower_swaps"] >= 2 and
                re.fullmatch("[0-9a-f]{64}", e.get("host_mode_sha256","")),
                "an inset requires separate measured persistence evidence")
    for k in ("background", "border"):
        require(type(a[k]) is str and re.fullmatch("#[a-fA-F0-9]{6}", a[k]), "bad palette")
    for k in ("preserve_box", "box"):
        box = a[k]
        require(type(box) is list and len(box) == 4 and all(interval(v, 0, 1) for v in box),
                "bad evidence region")
        x, y, w, h = box
        min_width = .18 if k == "preserve_box" and live else .65
        require(w >= min_width and h >= .15 and x+w <= 1.001 and y+h <= 1.001, "invalid evidence bounds")
    require(a["preserve_box"][3] >= (.20 if live else .35) and
            a["preserve_box"][1]+a["preserve_box"][3] <= a["box"][1]+.001,
            "preservation region must not be overwritten")
    require(interval(a["dwell_sec"], .45, 25) and interval(a["swap_sec"], 0, 1.5) and
            a["swap_sec"] < a["dwell_sec"] and interval(a["border_pct"], 0, .04),
            "unsupported document motion or margin")


class SourceHTML(HTMLParser):
    """Read original table cells or prose. Never execute HTML or external assets."""
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.rows, self.prose = [], []
        self.parts, self.tag, self.row = [], None, []
        self.blocked = 0

    def handle_starttag(self, tag, attrs):
        if tag in ("script", "style", "noscript"):
            self.blocked += 1
        if self.blocked:
            return
        if tag == "tr":
            self.row = []
        if tag in ("td", "th", "p", "h1", "h2", "title"):
            self.tag, self.parts = tag, []

    def handle_data(self, text):
        if self.tag and not self.blocked:
            self.parts.append(text)

    def handle_endtag(self, tag):
        if tag in ("script", "style", "noscript"):
            self.blocked = max(0, self.blocked-1)
        if self.blocked:
            return
        if tag == self.tag:
            value = " ".join("".join(self.parts).split())
            if tag in ("td", "th"):
                self.row.append(value)
            elif value:
                self.prose.append((tag, value))
            self.tag = None
        if tag == "tr" and self.row:
            self.rows.append(self.row)


def table_observation(rows, as_of):
    """Select a same-month value from the original table; never assume column 1."""
    month = date.fromisoformat(as_of).strftime("%Y-%m")
    headers = [(n, row.index(month)) for n, row in enumerate(rows) if row.count(month) == 1]
    require(len(headers) == 1, "no unique matching table month")
    r, col = headers[0]
    require(col > 0, "no item column for table observation")
    for n in range(r+1,len(rows)):
        row = rows[n]
        if len(row) <= col or not re.fullmatch(r"(?:\d+|\d{1,3}(?:,\d{3})+)(?:\.\d+)?", row[col]):
            continue
        short_text(row[0], 45)
        return dict(type="dated_table_cell", period=month, row=n, column=col,
                    name=row[0], raw=row[col])
    raise ValueError("no supported table data for date")


def dated_pair(words, groups, declared, as_of):
    """Match two witnessed headings by measured column centers and shared baseline."""
    require(declared == "MM/DD/YY" and len(groups) == 2, "unsupported date encoding")
    day = date.fromisoformat(as_of)
    xs = [(min(float(w.get("xMin")) for w in column)+
           max(float(w.get("xMax")) for w in column))/2 for column in groups]
    y0 = max(float(w.get("yMax")) for g in groups for w in g)
    gap = xs[1]-xs[0]
    require(gap > 0, "ambiguous heading order")
    by_col = [[], []]
    for w in words:
        text = w.text or ""
        if not re.fullmatch(r"\d{2}/\d{2}/\d{2}", text):
            continue
        x = (float(w.get("xMin"))+float(w.get("xMax")))/2
        y = float(w.get("yMin"))
        for i,cx in enumerate(xs):
            if abs(x-cx) < gap*.34 and y > y0:
                by_col[i].append((y, text))
    for y,left in sorted(by_col[0]):
        opposite = [v for yy,v in by_col[1] if abs(yy-y) <= 1.]
        if len(opposite) != 1 or sum(abs(yy-y) <= 1 for yy,_ in by_col[0]) != 1:
            continue
        dates = [datetime.strptime(s,"%m/%d/%y").date() for s in (left,opposite[0])]
        if dates[0] <= day <= dates[1]:
            return dict(type="date_pair", page=2, y=y, raw=[left,opposite[0]],
                        values=[d.isoformat() for d in dates], declared=declared)
    raise ValueError("no aligned date evidence for reporting day")


def supported_annotations(doc):
    require(("scope_note" in doc) == ("fact_summary" in doc), "incomplete document annotations")
    if "scope_note" not in doc:
        return False
    for k in ("fact_summary", "scope_note"):
        short_text(doc[k], 39)
        require(not re.search(r"[0-9%％$¥￥]", doc[k]), "unsourced numerical annotation")
    require(re.search("不代表|不等于|不提供|不说明|不包含|不能|无法|并非|未披露|并不",doc["scope_note"]),
            "scope note may only limit a claim")
    return True


def make_html(raw, doc, day):
    source = SourceHTML()
    source.feed(raw.decode("utf-8"))
    page = Image.new("RGB", (700, 760), "#fffefa")
    draw = ImageDraw.Draw(page)
    anchors = [w.casefold() for w in doc["witnesses"]]
    if source.rows and all(any(term in " ".join(row).casefold() for row in source.rows)
                           for term in anchors):
        cells = [row[:4] for row in source.rows if len(row) >= 3 and all(row[:3])][:12]
        require(len(cells) >= 3 and all(len(r) == len(cells[0]) for r in cells), "no verifiable table")
        for j, witness in enumerate(doc["witnesses"][:2]):
            label(draw, witness, (26, 30+j*36), 27-j*4, INK, 645, anchor="lm")
        for j, row in enumerate(cells):
            y = 93+51*j
            draw.rectangle((20, y, 680, y+50),
                fill=INK if j == 0 else ("#e1edf3" if j%2 else "#fffefa"))
            for k, value in enumerate(row):
                label(draw, value, (35+159*k,y+23), 23, "#ffffff" if not j else INK, 150,
                      "Bold" if not j else "Regular", "lm")
        sample = table_observation(source.rows, day) if supported_annotations(doc) else None
        return page, page.crop((20, 93, 680, 93+4*51)), "verified_table_excerpt", sample
    paragraphs = [s for tag, s in source.prose if tag == "p"]
    quote = next((s for s in paragraphs if all(term in s.casefold() for term in anchors)), None)
    require(quote and len(quote.split()) <= 21, "no short grounded excerpt")
    title = next((s for tag,s in source.prose if tag == "h1"), "")
    require(title and len(title.split()) <= 4, "missing compact source title")
    label(draw, title, (35, 50), 41, INK, 625, anchor="lm")
    draw.line((35, 94, 665, 94), fill=ACTIVE, width=3)
    # Use one complete short paragraph including both verified excerpts.
    words = quote.split()
    lines = []
    while words:
        line = words.pop(0)
        while words and len(line+" "+words[0]) <= 31:
            line += " "+words.pop(0)
        lines.append(line)
    require(len(lines) <= 8, "excerpt too long")
    for j,line in enumerate(lines):
        y = 142+52*j
        if any(term in line.casefold() for term in anchors):
            draw.rectangle((30,y-20,667,y+23),fill="#f9de9d")
        label(draw, line, (38,y), 33, INK, 621, "Regular", "lm")
    sample = dict(type="verified_quote", quote=quote) if supported_annotations(doc) else None
    return page, page.crop((20, 104, 680, 116+len(lines)*52)), "verified_paragraph_excerpt", sample


def make_pdf(raw, doc, day):
    # Use the same independently verified page as the catalog selector.
    args = ["-f", "2", "-l", "2"]
    box_xml = subprocess.check_output(["pdftotext", *args, "-bbox-layout", "-", "-"], input=raw, timeout=12)
    page = next(ElementTree.fromstring(box_xml).iterfind(".//{*}page"))
    words = list(page.iterfind(".//{*}word"))
    matches, headings = [], []
    for witness in doc["witnesses"][:2]:
        tokens = witness.casefold().split()
        for i in range(len(words)-len(tokens)+1):
            sample = words[i:i+len(tokens)]
            if [w.text.casefold() for w in sample] == tokens:
                matches.extend(sample)
                headings.append(sample)
                break
        else:
            raise ValueError("PDF witness has no renderable region")
    data = subprocess.check_output(["pdftoppm", *args, "-singlefile", "-scale-to", "2400",
                                    "-png", "-"], input=raw, timeout=12)
    page_im = Image.open(BytesIO(data)).convert("RGB")
    scale = page_im.width/float(page.get("width"))
    x0 = min(float(w.get("xMin")) for w in matches)
    x1 = max(float(w.get("xMax")) for w in matches)
    y0 = min(float(w.get("yMin")) for w in matches)
    crop = ((x0-7)*scale, (y0-5)*scale, (x1+6)*scale, (y0+92)*scale)
    excerpt = page_im.crop(tuple(round(c) for c in crop))
    sample = dated_pair(words, headings, doc.get("date_format"), day) if supported_annotations(doc) else None
    return page_im, excerpt, "verified_pdf_crop", sample


DOCUMENT_ACTION = re.compile(
    r"查阅|查看|查证|查找|可以查|去查|请查|翻开|打开|对照|参照|核对|见表|见图|据.{1,12}公布|"
    r"根据.{0,18}(?:文件|公告|数据|统计|报告|记录|资料)|来源[：:]")
NEGATED = re.compile(r"(?:不必|不要|不用|无需|无须|没有|不能|别|并非|不是|不需要|不查|不看|不引用)")


def source_intent(text):
    """A topic list is not a request to show source material."""
    return bool(DOCUMENT_ACTION.search(text) and not NEGATED.search(text))


def selected_sequences(cues, candidates, action, threshold):
    """Only adjacent, durationally compatible mentions of distinct documents qualify."""
    require(all(m["status"] == "verified_document_candidate" for m in candidates),
            "ambiguous source document match")
    sequences = []
    for m in candidates:
        idx = m["cue"]
        cue = cues[idx]
        relative = (cue["end"]-cue["start"])/action["dwell_sec"]
        if not .45 <= relative <= 2.5:
            continue
        identity = (m["collection"], m["publisher"])
        if sequences:
            prev = sequences[-1][-1]
            same = identity == (prev["collection"], prev["publisher"])
            next_cue = idx == prev["cue"]+1
            linked = cue["start"]-cues[prev["cue"]]["end"] < action["dwell_sec"]*.5
        if not sequences or not (same and next_cue and linked):
            sequences.append([])
        sequences[-1].append(m)
    out = []
    for group in sequences:
        if len(group) < threshold:
            continue
        # A documented lookup at the start opens a bounded series. Mere
        # names, repeated tags or a negated lookup may not start a cut.
        if not source_intent(cues[group[0]["cue"]]["text"]):
            continue
        require(len(group) <= 4, "longer dossiers need a separate learned presentation")
        require(len({i["document_sha256"] for i in group}) == len(group), "duplicate document")
        boundaries = []
        for member in group:
            i = member["cue"]
            start = cues[i]["start"]
            prev_end = cues[i-1]["end"] if i else 0
            boundaries.append([max(prev_end, start-action["swap_sec"]), start])
        j = group[-1]["cue"]
        end = cues[j]["end"]
        tail = min(end+action["swap_sec"], cues[j+1]["start"]) if j+1 < len(cues) else end
        out.append(dict(members=group, changes=boundaries, leave=[end, tail]))
    return out


def index_panel(w, h, entries, docs, palette):
    """An unchanged dossier made from the selected source sheets, never a frame of the sample."""
    paper, line = palette
    im = Image.new("RGB", (w, h), paper)
    d = ImageDraw.Draw(im)
    x = round(w*.062)
    for row in range(0, h, 6):
        d.line((0,row,w,row), fill=mix(paper, line, .25))
    d.rectangle((x, int(.067*h), x+5, int(.11*h)), fill=ACTIVE)
    label(d, entries[0]["publisher"], (x+17,.087*h), .041*w, ACTIVE, .61*w, anchor="lm")
    label(d, f'{len(entries):02d}  份资料', (w-x,.087*h), .035*w, INK, .27*w, "Regular", "rm")
    label(d, entries[0]["collection"], (x,.195*h), .076*w, INK, .88*w, anchor="lm")
    d.line((x,.277*h,w-x,.277*h), fill=INK, width=2)
    rh = .70*h/len(entries)
    for j, row in enumerate(entries):
        mid = .277*h+(j+.5)*rh
        page = docs[row["document_id"]][0]
        width, height = int(w*.211), round(rh*.78)
        # A consistent thumbnail scale; crop vertically from the top, not the middle.
        thumb = ImageOps.fit(page, (width,height), method=Image.Resampling.LANCZOS, centering=(.5,0))
        ix, iy = w-x-width, round(mid-height/2)
        d.rectangle((ix+3,iy+4,ix+width+3,iy+height+4), fill=mix(paper,(0,0,0),.13))
        im.paste(thumb, (ix,iy))
        label(d, f"{j+1:02d}", (x,mid-.09*rh), .054*w, ACTIVE, .094*w, "number", "lm")
        label(d, row["label"], (x+.125*w,mid-.11*rh), .055*w, INK, .48*w, anchor="lm")
        host = urlparse(row["source_url"]).hostname
        label(d, host, (x+.125*w,mid+.19*rh), .03*w, INK, .48*w, "Regular", "lm")
        d.line((x, mid+.5*rh, w-x, mid+.5*rh), fill=mix(paper,(0,0,0),.25))
    return im


def observation_panel(im, d, doc, sample, ordinal, x):
    w, h = im.size
    fw = w-2*x
    label(d, f"{ordinal:02d}   "+doc["label"], (x,.16*h), w*.04, ACTIVE, fw*.47, anchor="lm")
    fields = doc["display_fields"]
    if sample["type"] == "dated_table_cell":
        label(d, sample["period"]+"   ·   "+fields[-1], (w-x,.16*h), .033*w, INK, fw*.50, "Regular", "rm")
        label(d, sample["name"], (x,.49*h), min(w*.076,h*.25), INK, .47*fw, anchor="lm")
        label(d, sample["raw"], (w-x,.49*h), min(.102*w,h*.32), ACTIVE, .49*fw, "number", "rm")
    elif sample["type"] == "verified_quote":
        label(d, doc["witnesses"][-1], (w-x,.16*h), .034*w, INK, fw*.50, "Regular", "rm")
        summary = doc["fact_summary"]
        cut = min((i for i in range(1,len(summary))), key=lambda i: abs(i-len(summary)/2)+
                  (0 if summary[i-1] in "，、的" else 4)+ (10 if summary[i] in "，、" else 0))
        for j,text in enumerate((summary[:cut],summary[cut:])):
            label(d, text, (x,h*(.396+j*.214)), min(w*.051,h*.163), INK, fw, anchor="lm")
    else:
        require(sample["type"] == "date_pair" and len(fields) >= 2, "unknown observation format")
        label(d, fields[0]+"  /  "+fields[1], (w-x,.16*h), .035*w, INK, fw*.48, "Regular", "rm")
        label(d, sample["values"][0], (x,.49*h), .066*w, INK, .435*fw, "number", "lm")
        label(d, "→", (w*.5,.49*h), .063*w, ACTIVE, .114*fw)
        label(d, sample["values"][1], (w-x,.49*h), .066*w, ACTIVE, .435*fw, "number", "rm")
    d.line((x,.755*h,w-x,.755*h), fill="#d0cabd")
    label(d, doc["scope_note"], (x,.864*h), min(w*.036,h*.12), INK, fw, "Regular", "lm")


def detail_panel(w, h, item, ordinal, doc, line, border, record):
    _, fragment, kind, sample = doc
    im = Image.new("RGB", (w,h), line)
    d = ImageDraw.Draw(im)
    d.rectangle((border,border,w-border-1,h-border-1), fill="#fffefa")
    x = border+round(.03*w)
    if sample:
        observation_panel(im, d, record, sample, ordinal, x)
        return im, kind
    width, height = round(.52*w), h-2*x
    require(height >= 98, "insufficient caption-safe document height")
    sample = ImageOps.contain(fragment, (width,height), method=Image.Resampling.LANCZOS)
    im.paste(sample, (w-x-sample.width, (h-sample.height)//2))
    label(d, f"{ordinal:02d}   "+item["label"], (x,.19*h), w*.04, ACTIVE, .41*w, anchor="lm")
    fields = item["display_fields"]
    require(1 <= len(fields) <= 4, "source field list too long")
    for j, value in enumerate(fields):
        cy = h*(.35+(j+.5)*.58/len(fields))
        label(d, value, (x,cy), min(.04*w, .50*h/len(fields)), INK, .419*w, "Bold", "lm")
    return im, kind


def matte(y, region, entry, paper, border, line):
    """Use only the measured presenter aperture. Keep the subject and issuer fixed."""
    x0,y0,w,h = region
    out = Image.new("RGB", (W,y), paper)
    draw = ImageDraw.Draw(out)
    draw.rectangle((x0-border, y0-border, x0+w+border-1, y0+h+border-1),fill=line)
    free = y-y0-h
    if free >= 75:
        label(draw, entry["collection"], (W/2,y0+h+free*.36),
              min(W*.06, free*.3), INK, W*.88)
        label(draw, entry["publisher"], (W/2,y0+h+free*.73),
              min(W*.034, free*.215), ACTIVE, W*.8, "Regular")
    return out


def source_panel(w, h, item, ordinal, doc, line, border, record):
    """Keep a verified primary-source view alongside the large, legible observation."""
    require(h >= 268, "inset evidence area cannot hold both the document and observation")
    _, fragment, _, obs = doc
    require(obs, "an inset must carry a source-bound observation")
    data_height = min(196, round(.61*h))
    fact, _ = detail_panel(w,data_height,item,ordinal,doc,line,border,record)
    out = Image.new("RGB", (w,h), "#fffefa")
    op = ImageDraw.Draw(out)
    band = h-data_height
    inset = max(border+5, 10)
    key = urlparse(item["source_url"]).hostname
    label(op, key, (inset, band*.23), .029*w, INK, .376*w, "Regular", "lm")
    fields = record["display_fields"]
    for i,field in enumerate(fields):
        label(op, field, (inset,band*(.355+.62*(i+.5)/len(fields))),
              min(.037*w, .48*band/len(fields)), INK, .375*w, "Bold", "lm")
    proof = ImageOps.contain(fragment,(int(w*.56),band-border*4),method=Image.Resampling.LANCZOS)
    out.paste(proof,(w-inset-proof.width,(band-proof.height)//2))
    out.paste(fact, (0,band))
    return out


class Documents:
    def __init__(self, index_file, root, db, cues, primary, primary_hash, as_of):
        recipe, digest = read_candidate(db, OP, validate)
        index = parse(index_file.read_bytes())
        require(index.get("collection") and index.get("publisher"), "missing stable source identity")
        catalog = verified_catalog(index, root)
        candidates = select(cues, catalog)
        a = recipe["action"]
        groups = selected_sequences(cues, candidates, a, recipe["condition"]["min_assets"])
        require(recipe["evidence"].get("source_sha256") == primary_hash,
                "mixed discovery source identities")
        self.count = 0
        self.live = a["preserve"] == "narrator_inset"
        self.host_frames = 0
        self.scenes = []
        self.receipt = dict(recipe_sha256=digest, recipe_id=OP, candidate_only=True,
            index_sha256=sha(index_file), action=a, condition=recipe["condition"],
            source_observations={},
            matched_cues=[x["cue"] for x in candidates], groups=groups, renderers={},
            decision="use_documents" if groups else "insufficient_documentary_intent_or_sequence",
            guard="explicit non-negated source lookup followed by adjacent distinct verified documents",
            limitations=["Index and document typography are adapter choices, not independently learned.",
                         "HTML is re-typeset; PDF thumbnail is real. Large values are literal source cells or aligned dates.",
                         "Bilingual source summaries are provided metadata, not automatic semantic verification."])
        x, y, w, h = bounded_box(a["box"])
        xx, yy, ww, hh = bounded_box(a["preserve_box"])
        h = min(CAPTION_TOP-6-y,h)
        require(h >= 145 and yy+hh <= y+1, "unsupported layout")
        paper, line = [ImageColor.getrgb(a[k]) for k in ("background","border")]
        border = max(1, round(W*a["border_pct"]))
        self.receipt["slot_px"] = [x,y,w,h]
        self.receipt["context_px"] = [xx,yy,ww,hh]
        self.receipt["presenter_transform"] = "current_source_frame_center_cover" if self.live else None
        self.receipt["presenter_frames"] = 0
        for group in groups:
            if "enter" in primary:
                require(group["leave"][1] <= primary["enter"][0] or
                        group["changes"][0][0] >= primary["leave"][1], "overlapping evidence actions")
            docs = {}
            for item in group["members"]:
                key = item["document_id"]
                doc = catalog[key]
                raw = (root / doc["sha256"]).read_bytes()
                docs[key] = (make_pdf if doc["type"]=="application/pdf" else make_html)(raw,doc,as_of)
                self.receipt["renderers"][key] = docs[key][2]
                if docs[key][3]:
                    self.receipt["source_observations"][key] = docs[key][3]
            static = (matte(y,(xx,yy,ww,hh),group["members"][0],paper,border,line)
                      if self.live else index_panel(ww,hh,group["members"],docs,(paper,line)))
            frames = []
            for ordinal,item in enumerate(group["members"], 1):
                plate = Image.new("RGB", (W,H), INK)
                plate.paste(static, (0,0) if self.live else (xx,yy))
                params = (w,h,item,ordinal,docs[item["document_id"]],line,border,catalog[item["document_id"]])
                slot = source_panel(*params) if self.live else detail_panel(*params)[0]
                plate.paste(slot,(x,y))
                frames.append(plate)
            self.scenes.append((group,frames))

    def annotate(self, rows):
        for group, _ in self.scenes:
            for item in group["members"]:
                row = rows[item["cue"]]
                require(row["op"] == "keep_host", "overlapping document decision")
                row.update(op=OP, reason="adjacent_verified_sources", document_id=item["document_id"])

    def frame(self, host, t, *, entry_backdrop=None):
        for group, frames in self.scenes:
            end, tail = group["leave"]
            if not group["changes"][0][0] <= t < tail:
                continue
            self.count += 1
            # A same-topic preview may keep the previous chart as the initial
            # substrate. The actual presenter inset always uses live host.
            previous = entry_backdrop if entry_backdrop is not None and t<group["changes"][0][1] else host
            if self.live:
                x, y, width, height = self.receipt["context_px"]
                inset = ImageOps.fit(host,(width,height),method=Image.Resampling.BICUBIC)
                self.host_frames += 1
                self.receipt["presenter_frames"] = self.host_frames
            for plate, (a,b) in zip(frames, group["changes"]):
                if t < a:
                    return previous
                nxt = plate
                if self.live:
                    nxt = plate.copy()
                    nxt.paste(inset,(x,y))
                if t < b:
                    return Image.blend(previous,nxt,ease((t-a)/(b-a)))
                previous = nxt
            if t > end:
                return Image.blend(previous,host,ease((t-end)/(tail-end)))
            return previous
        return None
