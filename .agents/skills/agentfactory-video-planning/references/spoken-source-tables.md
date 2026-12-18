When the selected template requests spoken_tables, author paragraph.spoken_tables from the approved narration. A topic title and a financial table have different jobs and independent lifetimes. Never keep a blank table or a persistent topic badge across intervening speech. If the opener names the subject before the narration returns to the document, use `opening_title: {cue: <first topic cue>, text_anchor: <short verbatim subject also found in title_anchor>, clear_at: cue_end}`. This opens a compact topic title at that sentence and removes it at its actual end. Leave the speaker unobstructed between it and the table. For re-entry, set intro_cue to the actual document introduction, title_anchor to its short neutral spoken name, and entry_anchor to the exact contiguous phrase that introduces it (including title_anchor); the compiler resolves the first word of that phrase, not the start of its cue. Do not supply frames. If the ledger is already relevant at its first sentence with evidence in that same or immediately following cue, it may open there without a separate opening title. For every independently approved factual source cue append one row with its zero-based cue and spoken_anchor copied from the approved offer that clears disclosure of all its fields. Do not write display amounts, source labels, dates or a separate timeline: the compiler binds the locked source fields and explicitly authored reading interval in each moment's project_proof. Keep disclosed rows stable across related speech, emphasize only the newly spoken row. Start a different table across changes of primary document or explanatory exhibit; never cover a diagram. No screenshot fallback. Do not publish a row without proof or enough stable reading time. Example format (illustrative cues and text only):
  spoken_tables:
    - opening_title: {cue: 0, text_anchor: 预算, clear_at: cue_end}
      intro_cue: 2
      entry_anchor: 现在来看预算表
      title_anchor: 预算表
      rows:
        - cue: 3
          spoken_anchor: 本季预算增加

Plan the full story, not just its final factual rows. When approved narration introduces the verified primary publisher before the first result, add the verified source at the exact publisher phrase. Then disclose the matching reporting period at its own exact words, only if actually spoken. Use `context` inside that same table; there is no separate source graphic. Copy excerpts exactly, not normalized date text; the host matches the original word clock, verified source and date, and derives the frames. The table grows around useful content, not decoration. Nothing numerical from any result row is authorized by this preface. Do not add context to a quiet presenter beat or just to fill time.

Example (illustrative wording/cue ID, use actual approved cues):
  context:
    cue: 3
    publisher_anchor: 统计局
    period_anchor: 二零二五年九月末

Judge each locked beat from the opening question through pivots, evidence, and closing payoff. A quiet, same-subject explanation may intentionally hold; evidence and visual contrasts must produce an actual source-bound state change. Color, decorative motion or a change in cut count without a change in what the viewer can understand do not realize a beat.
