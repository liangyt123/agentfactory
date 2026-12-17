// Keep visible wording and clip timings intact. ICU supplies word boundaries;
// a number and its following CJK counter/unit should not straddle two lines.
(() => {
  if (typeof Intl.Segmenter !== "function") return;
  const words = new Intl.Segmenter("zh-CN", {granularity: "word"});
  const han = /\p{Script=Han}/u;
  const number = /^(?:\p{Decimal_Number}+(?:[.,]\p{Decimal_Number}+)*|[零〇一二两兩三四五六七八九十百千万萬亿億]+)$/u;
  const scale = /^[十百千万萬亿億]+$/u;
  const percent = /^[%％]/u;
  function units(text) {
    const parts = [...words.segment(text)];
    const result = [];
    for (let i = 0; i < parts.length; i++) {
      let {segment, index} = parts[i];
      if (number.test(segment)) {
        while (i + 1 < parts.length && scale.test(parts[i + 1].segment))
          segment += parts[++i].segment;
        const next = parts[i + 1];
        if (next && ((next.isWordLike && han.test(next.segment)) || percent.test(next.segment)))
          segment += parts[++i].segment;
      }
      result.push({segment, index, atomic: [...segment].length > 1 &&
        (han.test(segment) || number.test(segment) || /[%％]$/u.test(segment))});
    }
    return result;
  }
  for (const caption of document.querySelectorAll(".caption")) {
    let offset = 0;
    const spans = units(caption.textContent);
    for (const node of [...caption.childNodes]) {
      if (node.nodeName === "BR" && spans.some(({segment, index, atomic}) =>
        atomic && index < offset && index + segment.length > offset)) {
        node.remove();
        caption.classList.remove("caption-tail-joined", "caption-tail-large");
      }
      offset += node.textContent.length;
    }
    caption.normalize();
    for (const node of [...caption.childNodes]) {
      if (node.nodeType !== Node.TEXT_NODE) continue; // Existing protected names.
      const fragment = document.createDocumentFragment();
      for (const {segment, atomic} of units(node.textContent)) {
        if (!atomic || [...segment].length > 12) {
          fragment.append(segment);
          continue;
        }
        const span = document.createElement("span");
        span.className = "caption-atomic";
        span.textContent = segment;
        fragment.append(span);
      }
      node.replaceWith(fragment);
    }
  }
})();
