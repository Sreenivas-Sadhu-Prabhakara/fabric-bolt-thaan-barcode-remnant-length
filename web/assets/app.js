/* Fabric Bolt (Thaan) Barcode & Remnant-Length Tracker — the local interface.
 *
 * Every rule lives in the Go package behind /api. This file reads the answers
 * and draws them; it works nothing out for itself, so there is no second copy
 * of the shade-lot logic, the rounding rule or the reconciliation test to
 * drift out of step with the one that is tested.
 *
 * In particular it NEVER does arithmetic on a length or an amount. Lengths
 * cross the boundary as strings of metres and come back as integer
 * millimetres with a formatted string beside them; JavaScript numbers are
 * IEEE doubles, and the whole data model exists to keep cloth out of them.
 *
 * Everything is built with createElement and textContent rather than
 * innerHTML: a design code or a customer name is whatever the counter typed,
 * and it goes into the page as text and never as markup. */
(function () {
  "use strict";

  /* ---------- helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  /* metres(mm) formats integer millimetres as metres for display only. It is
   * string arithmetic — no division, because 1 mm / 1000 in a double is not
   * 0.001 and a stock figure must not be the first place anybody learns
   * that. */
  function metres(mm) {
    if (mm === undefined || mm === null) return "";
    var negative = mm < 0;
    var text = String(negative ? -mm : mm);
    while (text.length < 4) text = "0" + text;
    var out = text.slice(0, text.length - 3) + "." + text.slice(text.length - 3);
    return (negative ? "-" : "") + out;
  }

  function m(mm) { return metres(mm) + " m"; }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (key) {
      var value = params[key];
      if (value === undefined || value === null || value === "") return;
      parts.push(encodeURIComponent(key) + "=" + encodeURIComponent(value));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(path, options) {
    return fetch(path, options).then(function (response) {
      return response.json().catch(function () {
        /* A body that is not JSON is a failure, and it must read as one
         * rather than as an empty result. */
        throw new Error("The tool returned something this page could not read (HTTP " + response.status + ").");
      }).then(function (body) {
        if (!response.ok) throw new Error(body && body.error ? body.error : "HTTP " + response.status);
        return body;
      });
    });
  }

  function fill(select, options, selected, placeholder) {
    clear(select);
    if (placeholder) {
      /* An <option> with no explicit value submits its own label text. Every
       * option this page builds is given a value, placeholders included. */
      var blank = el("option", null, placeholder);
      blank.value = "";
      select.appendChild(blank);
    }
    options.forEach(function (option) {
      var node = el("option", null, option.label);
      node.value = option.value;
      if (option.value === selected) node.selected = true;
      select.appendChild(node);
    });
  }

  function derivedLine(parent, sentence) {
    if (!sentence) return;
    var p = el("p", "derived");
    p.appendChild(el("strong", null, "Derived from: "));
    p.appendChild(document.createTextNode(sentence));
    parent.appendChild(p);
  }

  /* ---------- state ---------- */

  var state = null;
  var currentTab = "serve";
  var currentBolt = "";

  function asOf() { return byId("asof").value || ""; }

  function show(tab) {
    currentTab = tab;
    ["serve", "stock", "bolt", "record", "measure", "remnants", "data"].forEach(function (name) {
      byId("panel-" + name).hidden = name !== tab;
    });
    Array.prototype.forEach.call(document.querySelectorAll(".tabs button"), function (button) {
      button.setAttribute("aria-pressed", button.getAttribute("data-tab") === tab ? "true" : "false");
    });
    refreshTab();
  }

  function refreshTab() {
    if (currentTab === "stock") loadStock();
    if (currentTab === "measure") { loadMeasureList(); loadDrift(); }
    if (currentTab === "remnants") { loadRemnants(); loadMovement(); }
    if (currentTab === "bolt" && currentBolt) loadBolt(currentBolt);
  }

  /* ---------- state load ---------- */

  function loadState() {
    return api("/api/state" + query({ asOf: asOf() })).then(function (body) {
      state = body;
      byId("data-file").textContent = body.dataFile.split("/").pop();
      byId("data-file-full").textContent = body.dataFile;
      if (!byId("asof").value) byId("asof").value = body.today;
      if (!byId("f-date").value) byId("f-date").value = body.today;

      fill(byId("kind"), body.kinds, byId("kind").value || "cut", null);
      fill(byId("f-basis"), body.bases, byId("f-basis").value || "measured", null);
      fill(byId("f-width"), body.widths, byId("f-width").value || "1118", null);

      var designs = body.designs.map(function (d) {
        return { value: d.design, label: d.design + " (" + d.bolts + " bolt" + (d.bolts === 1 ? "" : "s") + ")" };
      });
      var keepDesign = byId("need-design").value;
      fill(byId("need-design"), designs, keepDesign, "— choose a design —");
      fillLots();

      byId("s-name").value = body.shop.name || "";
      byId("s-place").value = body.shop.place || "";
      byId("s-currency").value = body.shop.currency || "INR";
      byId("s-remnant").value = metres(body.settings.remnantThresholdMM);
      byId("s-window").value = body.settings.movementWindowDays;
      byId("s-redays").value = body.settings.reverifyAfterDays;
      byId("s-recut").value = metres(body.settings.reverifyAfterCutMM);

      drawFaults(body.faults);
      drawLedger(body.ledger);
      drawKindForm();
      refreshTab();
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  function fillLots() {
    var design = byId("need-design").value;
    var lots = [];
    (state.designs || []).forEach(function (d) {
      if (d.design === design) {
        d.lots.forEach(function (lot) { lots.push({ value: lot, label: "lot " + lot }); });
      }
    });
    fill(byId("need-lot"), lots, byId("need-lot").value, "any lot (compare them)");
  }

  function drawFaults(faults) {
    var box = byId("faults");
    clear(box);
    if (!faults || !faults.length) return;
    var panel = el("div", "verdict no");
    panel.appendChild(el("div", "k", "Reconciliation"));
    panel.appendChild(el("div", "v", faults.length + " entr" + (faults.length === 1 ? "y does" : "ies do") + " not reconcile"));
    panel.appendChild(el("div", "sub", "A cut longer than the bolt had was recorded. That is not a state cloth can be in: either a cut went unrecorded or a length was measured wrongly. Measure the bolt and record a re-measure, or correct the entry that is wrong."));
    var list = el("ul", "warnlist");
    faults.forEach(function (fault) {
      var item = el("li", "severe", fault.message);
      list.appendChild(item);
    });
    panel.appendChild(list);
    box.appendChild(panel);
  }

  /* ---------- can we serve this ---------- */

  function askAvailability() {
    var design = byId("need-design").value;
    if (!design) { flash("Choose a design first.", "warn"); return; }
    api("/api/availability" + query({
      design: design, lot: byId("need-lot").value,
      metres: byId("need-metres").value, asOf: asOf()
    })).then(drawAnswer).catch(function (err) { flash(err.message, "bad"); });
  }

  function drawAnswer(answer) {
    flash("");
    var box = byId("serve-answer");
    clear(box);

    var tone = "unknown";
    if (answer.outcome === "one-bolt") tone = "yes";
    else if (answer.outcome === "one-lot") tone = "pieces";
    else if (answer.outcome === "spans-lots" || answer.outcome === "short") tone = "no";

    var verdict = el("div", "verdict " + tone);
    verdict.appendChild(el("div", "k", answer.needMM > 0 ? m(answer.needMM) + " of " + answer.design : answer.design));
    verdict.appendChild(el("div", "v", answer.headline));
    if (answer.outcome === "short") {
      verdict.appendChild(el("div", "sub", "Short by " + m(answer.shortfallMM) + ". The most any single dye lot can give is " + m(answer.bestLotMM) + "."));
    } else if (answer.needMM > 0) {
      verdict.appendChild(el("div", "sub", "The most any single dye lot can give is " + m(answer.bestLotMM) + " — that is the honest answer to “how much matching cloth have you got”."));
    }
    box.appendChild(verdict);

    if (answer.warnings && answer.warnings.length) {
      var list = el("ul", "warnlist");
      answer.warnings.forEach(function (warning, index) {
        list.appendChild(el("li", index === 0 && answer.outcome === "spans-lots" ? "severe" : null, warning));
      });
      box.appendChild(list);
    }

    if (answer.plan && answer.plan.length) {
      var plan = el("div", "plan");
      plan.appendChild(el("h3", "sub", "Cut it from these bolts, in this order"));
      answer.plan.forEach(function (piece) {
        var step = el("div", "step" + (piece.leavesRemnant ? " remnant" : ""));
        step.appendChild(el("span", "code", piece.code));
        step.appendChild(el("span", "take", "take " + m(piece.takeMM)));
        var rest = "has " + m(piece.remainingMM) + ", leaves " + m(piece.leavesMM);
        if (piece.rack) rest += " · rack " + piece.rack;
        if (!piece.verified) rest += " · length never measured here";
        if (piece.leavesRemnant) rest += " · leaves a remnant";
        step.appendChild(el("span", "rest", rest));
        plan.appendChild(step);
      });
      box.appendChild(plan);
    }

    if (answer.lots && answer.lots.length) {
      box.appendChild(el("h3", "sub", "What is on the rack, lot by lot"));
      var note = el("p", "hint", "These totals are kept apart on purpose. Cloth from two dye lots does not match, so adding them together would answer a question nobody asked.");
      box.appendChild(note);
      var grid = el("div", "lots");
      answer.lots.forEach(function (lot) {
        var card = el("div", "lot" + (lot.unmarked ? " unmarked" : ""));
        card.appendChild(el("h4", null, "lot " + lot.shadeLot));
        card.appendChild(el("div", "tot", m(lot.totalMM)));
        card.appendChild(el("div", "meta", lot.pieces.length + " bolt" + (lot.pieces.length === 1 ? "" : "s") +
          " · longest " + m(lot.longestMM) + (lot.allVerified ? " · measured" : " · partly on supplier figures")));
        var list2 = el("ul");
        lot.pieces.forEach(function (piece) {
          var item = el("li");
          item.appendChild(el("span", "c2", piece.code));
          item.appendChild(el("span", "sp2", m(piece.remainingMM)));
          list2.appendChild(item);
        });
        card.appendChild(list2);
        grid.appendChild(card);
      });
      box.appendChild(grid);
    }
    derivedLine(box, answer.basis);
  }

  /* ---------- stock ---------- */

  function loadStock() {
    api("/api/stock" + query({ asOf: asOf() })).then(function (body) {
      drawCounts(byId("stock-counts"), state ? state.counts : null);
      drawValuation(body);
      var tbody = byId("stock-table").querySelector("tbody");
      clear(tbody);
      byId("stock-empty").hidden = body.rows.length > 0;
      byId("stock-table").hidden = body.rows.length === 0;
      body.rows.forEach(function (row) {
        var tr = el("tr", "clickable " + rowTone(row));
        tr.appendChild(tdText(row.code, "mono"));
        tr.appendChild(tdText(row.design));
        var lot = el("td");
        lot.appendChild(el("span", "chip lot", row.shadeLot));
        tr.appendChild(lot);
        tr.appendChild(tdText(row.remainingKnown ? m(row.remainingMM) : "not known", "num"));
        tr.appendChild(tdText(basisWord(row)));
        tr.appendChild(tdText(row.valueKnown ? body.currency + row.valueText : "—", "num"));
        tr.appendChild(tdText(row.rack || "—"));
        var acts = el("td", "acts");
        var open = el("button", null, "Open");
        open.type = "button";
        acts.appendChild(open);
        tr.appendChild(acts);
        tr.addEventListener("click", function () { currentBolt = row.code; show("bolt"); });
        tbody.appendChild(tr);
      });
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  function rowTone(row) {
    if (row.faults && row.faults.length) return "bad";
    if (!row.remainingKnown) return "unknown";
    if (row.remnant) return "remnant";
    return "";
  }

  function basisWord(row) {
    if (row.faults && row.faults.length) return "not reconciled";
    if (!row.remainingKnown) return "never measured";
    if (row.verified) return "measured " + (row.verifiedOn || "");
    return "supplier's ticket only";
  }

  function tdText(text, className) { return el("td", className, text); }

  function drawCounts(box, counts) {
    clear(box);
    if (!counts) return;
    [
      { n: counts.bolts, l: "bolts", c: "tool" },
      { n: counts.verified, l: "measured here", c: "green" },
      { n: counts.unverified, l: "not verified", c: "amber" },
      { n: counts.lengthUnknown, l: "length unknown", c: "amber" },
      { n: counts.remnants, l: "remnants", c: "" },
      { n: counts.faulted, l: "not reconciled", c: "red" }
    ].forEach(function (item) {
      var card = el("div", "c " + item.c);
      card.appendChild(el("div", "n", item.n));
      card.appendChild(el("div", "l", item.l));
      box.appendChild(card);
    });
  }

  function drawValuation(body) {
    var box = byId("valuation");
    clear(box);
    var val = body.valuation;
    box.appendChild(el("div", "k", "Stock value, derived from the ledger"));
    box.appendChild(el("div", "big", body.currency + val.totalText + " over " + m(val.totalMM)));
    var split = el("dl", "split");
    [
      ["Measured by this shop", val.measuredBolts + " bolts · " + m(val.measuredMM) + " · " + body.currency + val.measuredText],
      ["On supplier figures only", val.supplierFigureBolts + " bolts · " + m(val.supplierFigureMM) + " · " + body.currency + val.supplierFigureText],
      ["Length unknown, NOT valued", val.unknownBolts + " bolts"],
      ["Not reconciled, excluded", val.faultedBolts + " bolts"]
    ].forEach(function (pair) {
      var wrap = el("div");
      wrap.appendChild(el("dt", null, pair[0]));
      wrap.appendChild(el("dd", null, pair[1]));
      split.appendChild(wrap);
    });
    box.appendChild(split);
    box.appendChild(el("p", "caveat", val.caveat));
    box.appendChild(el("p", "rule", val.roundingRule));
  }

  /* ---------- one bolt ---------- */

  function loadBolt(code) {
    currentBolt = code;
    api("/api/bolt" + query({ code: code, asOf: asOf() })).then(function (body) {
      drawBolt(body);
      flash("");
    }).catch(function (err) {
      var box = byId("bolt-detail");
      clear(box);
      var panel = el("div", "verdict no");
      panel.appendChild(el("div", "k", "Scan"));
      panel.appendChild(el("div", "v", "No such bolt"));
      panel.appendChild(el("div", "sub", err.message));
      box.appendChild(panel);
    });
  }

  function drawBolt(body) {
    var bolt = body.bolt;
    var box = byId("bolt-detail");
    clear(box);

    var card = el("div", "boltcard");
    card.appendChild(el("h3", null, bolt.code));
    card.appendChild(el("p", "sub3", bolt.design + " · lot " + bolt.shadeLot + " · width " + m(bolt.widthMM)));

    var chips = el("div", "chips");
    chips.appendChild(el("span", "chip lot", "lot " + bolt.shadeLot));
    chips.appendChild(el("span", "chip " + (bolt.verified ? "green" : "amber"),
      bolt.verified ? "measured here " + bolt.verifiedOn : "never measured here"));
    if (bolt.remnant) chips.appendChild(el("span", "chip", "remnant"));
    if (bolt.faults && bolt.faults.length) chips.appendChild(el("span", "chip red", "not reconciled"));
    card.appendChild(chips);

    var dl = el("dl");
    function pair(term, value, className) {
      var wrap = el("div");
      wrap.appendChild(el("dt", null, term));
      wrap.appendChild(el("dd", className, value));
      dl.appendChild(wrap);
    }
    if (bolt.remainingKnown) pair("Remaining", m(bolt.remainingMM), "big2");
    else pair("Remaining", "NOT KNOWN", "unknown");
    pair("Started at", bolt.startKnown ? m(bolt.startMM) : "not recorded", bolt.startKnown ? null : "unknown");
    pair("Cuts recorded", bolt.cutCount + " · " + m(bolt.cutTotalMM));
    pair("Value", body.valueKnown ? (state ? state.currency : "") + body.value : "no value can be derived");
    pair("Rack", bolt.rack || "—");
    pair("Received", bolt.receivedOn + " · " + bolt.startBasis);
    if (bolt.verified) pair("Cut since measured", m(bolt.cutSinceVerifyMM) + " · " + bolt.daysSinceVerify + " days");
    if (bolt.driftMeasured) pair("Drift to date", m(bolt.driftTotalMM) + " (" + m(bolt.driftPer100MCut) + " per 100 m cut)");
    card.appendChild(dl);
    derivedLine(card, bolt.remaining.sentence);
    box.appendChild(card);

    if (bolt.faults && bolt.faults.length) {
      var list = el("ul", "warnlist");
      bolt.faults.forEach(function (fault) { list.appendChild(el("li", "severe", fault.message)); });
      box.appendChild(list);
    }

    if (bolt.measurements && bolt.measurements.length) {
      box.appendChild(el("h3", "sub", "Every time this bolt was measured"));
      bolt.measurements.forEach(function (measure) {
        var row = el("div", "driftrow" + (measure.driftMM < 0 ? " over" : ""));
        row.appendChild(el("h4", null, measure.on + " — the rule said " + m(measure.measuredMM)));
        var line = el("div", "m", measure.driftKnown
          ? "The ledger said " + m(measure.recordedBeforeMM) + ", so the roll was " +
            m(Math.abs(measure.driftMM)) + (measure.driftMM >= 0 ? " short of" : " over") + " the book, over " +
            m(measure.cutSinceLastMM) + " cut since the last measurement."
          : "There was no earlier length to compare against, so this measurement establishes the length and reveals no drift.");
        line.appendChild(el("span", "why", "Reason: " + measure.reason + (measure.by ? " — " + measure.by : "")));
        row.appendChild(line);
        box.appendChild(row);
      });
    }

    var labelBox = el("div", "labelbox");
    labelBox.appendChild(el("h3", "sub", "Bolt label"));
    var img = el("img");
    img.src = "/api/label.svg" + query({ code: bolt.code });
    img.alt = "Code 128 label for bolt " + bolt.code;
    labelBox.appendChild(img);
    labelBox.appendChild(el("p", "derived", "The label carries the design, the shade lot and the starting length — not the remaining length, which would be wrong the moment the next cut is made. No claim is made that it scans on your hardware: print one and try it."));
    box.appendChild(labelBox);

    box.appendChild(el("h3", "sub", "This bolt's ledger"));
    box.appendChild(ledgerTable(body.ledger));
  }

  function ledgerTable(lines) {
    var wrap = el("div", "tablewrap");
    var table = el("table", "breakdown board");
    var head = el("thead");
    var headRow = el("tr");
    ["#", "What", "Event date", "Recorded", "Metres", "Detail"].forEach(function (label, index) {
      headRow.appendChild(el("th", index === 0 || index === 4 ? "num" : null, label));
    });
    head.appendChild(headRow);
    table.appendChild(head);
    var body = el("tbody");
    lines.forEach(function (line) {
      var tr = el("tr", line.dead ? "dead" : "");
      tr.appendChild(tdText(line.seq, "num"));
      tr.appendChild(tdText(line.kindLabel));
      tr.appendChild(tdText(line.eventDate || "—"));
      tr.appendChild(tdText((line.recordedAt || "").slice(0, 16).replace("T", " ")));
      tr.appendChild(tdText(line.kind === "relocate" ? "—" : m(line.lengthMM || 0), "num"));
      tr.appendChild(tdText(detailOf(line)));
      body.appendChild(tr);
    });
    table.appendChild(body);
    wrap.appendChild(table);
    return wrap;
  }

  function detailOf(line) {
    var bits = [];
    if (line.basis) bits.push(line.basis);
    if (line.reason) bits.push("reason: " + line.reason);
    if (line.ref) bits.push("bill " + line.ref);
    if (line.customer) bits.push(line.customer);
    if (line.rack) bits.push("to rack " + line.rack);
    if (line.by) bits.push("by " + line.by);
    if (line.note) bits.push(line.note);
    if (line.supersedes) bits.push("replaces entry " + line.supersedes);
    if (line.supersededBy) bits.push("REPLACED by entry " + line.supersededBy);
    if (line.recordedDays > 0) bits.push("recorded " + line.recordedDays + " day(s) after the asserted date");
    return bits.join(" · ") || "—";
  }

  /* ---------- the record form ---------- */

  function drawKindForm() {
    var kind = byId("kind").value;
    byId("form-receive").hidden = kind !== "receive";
    byId("field-reason").hidden = kind !== "remeasure";
    byId("field-cut-refs").hidden = kind !== "cut";
    byId("field-rack").hidden = kind !== "relocate" && kind !== "receive";

    var basis = byId("f-basis").value;
    var wantsLength = kind === "cut" || kind === "remeasure" || (kind === "receive" && basis !== "not-recorded");
    byId("field-metres").hidden = !wantsLength;

    var hint = "";
    if (kind === "cut") hint = "how many metres came off the bolt — 2.35 is 2350 mm";
    if (kind === "remeasure") hint = "what the rule actually said, now";
    if (kind === "receive") hint = "the starting length on the roll";
    byId("metres-hint").textContent = hint;

    byId("basis-note").textContent = basis === "not-recorded"
      ? "Nothing will be invented: this bolt will show its length as NOT KNOWN everywhere, it will be in no stock total, and it will be at the top of the list of bolts to measure. That is the truth, and it is more useful than a guess."
      : (basis === "supplier-label"
        ? "The figure will be used, and it will be labelled as the supplier's everywhere it appears. The bolt will not count as verified until somebody here puts a rule on it."
        : "The bolt counts as verified from this date.");

    var lot = byId("f-lot").value.trim().toUpperCase();
    byId("lot-note").textContent = (lot === "" || lot === "UNMARKED")
      ? "If the bolt carries no lot marking, type UNMARKED. This tool then treats it as matching NO other bolt — including the other unmarked bolts of the same design — because an unmarked bolt is not known to match anything."
      : "";
  }

  function saveEntry() {
    var kind = byId("kind").value;
    var payload = {
      kind: kind,
      boltCode: byId("f-code").value,
      eventDate: byId("f-date").value,
      metres: byId("f-metres").value,
      basis: kind === "receive" ? byId("f-basis").value : "",
      reason: byId("f-reason").value,
      ref: byId("f-ref").value,
      customer: byId("f-customer").value,
      rack: byId("f-rack").value,
      by: byId("f-by").value,
      note: byId("f-note").value,
      supersedes: parseInt(byId("f-supersedes").value, 10) || 0,
      design: byId("f-design").value,
      shadeLot: byId("f-lot").value,
      widthMM: byId("f-width").value,
      ratePerMetre: byId("f-rate").value,
      supplier: byId("f-supplier").value,
      supplierRef: byId("f-supref").value
    };
    var button = byId("save-entry");
    button.disabled = true;
    api("/api/entry", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload)
    }).then(function (body) {
      flash("Recorded as entry " + (body.ledger.length ? body.ledger[0].seq : "") + " against bolt " + body.bolt.code + ". " + body.bolt.remaining.sentence, "ok");
      byId("f-metres").value = "";
      byId("f-reason").value = "";
      byId("f-ref").value = "";
      byId("f-customer").value = "";
      byId("f-note").value = "";
      byId("f-supersedes").value = "";
      currentBolt = body.bolt.code;
      return loadState();
    }).catch(function (err) {
      flash(err.message, "bad");
    }).then(function () { button.disabled = false; });
  }

  /* ---------- measure and drift ---------- */

  function loadMeasureList() {
    api("/api/measure-list" + query({ asOf: asOf() })).then(function (body) {
      var box = byId("measure-list");
      clear(box);
      if (!body.tasks.length) {
        box.appendChild(el("p", "empty", "Every bolt on the register has been measured recently enough for your thresholds. That is a statement about your settings, not a guarantee about the cloth."));
        return;
      }
      body.tasks.forEach(function (task) {
        var card = el("div", "task p" + task.priority);
        var head = el("div");
        head.appendChild(el("span", "who2", task.code));
        head.appendChild(document.createTextNode(" — " + task.design + ", lot " + task.shadeLot + (task.rack ? ", rack " + task.rack : "")));
        card.appendChild(head);
        card.appendChild(el("p", "why2", task.why));
        box.appendChild(card);
      });
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  function loadDrift() {
    api("/api/drift" + query({ asOf: asOf() })).then(function (body) {
      var box = byId("drift");
      clear(box);
      box.appendChild(el("p", "hint", body.note));
      body.rows.forEach(function (row) {
        var card = el("div", "driftrow" + (row.totalDriftMM < 0 ? " over" : ""));
        card.appendChild(el("h4", null, row.code + " — " + row.design + ", lot " + row.shadeLot));
        card.appendChild(el("div", "m", row.note));
        row.events.forEach(function (measure) {
          var line = el("div", "m", measure.on + ": rule " + m(measure.measuredMM) +
            (measure.driftKnown ? ", ledger " + m(measure.recordedBeforeMM) + ", drift " + m(measure.driftMM) : ", no earlier figure to compare"));
          line.appendChild(el("span", "why", measure.reason));
          card.appendChild(line);
        });
        box.appendChild(card);
      });
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  /* ---------- remnants and movement ---------- */

  function loadRemnants() {
    api("/api/remnants" + query({ asOf: asOf() })).then(function (body) {
      var box = byId("remnants");
      clear(box);
      box.appendChild(el("p", "hint", body.note));
      if (body.pieces.length) {
        var wrap = el("div", "tablewrap");
        var table = el("table", "breakdown board");
        var head = el("thead");
        var headRow = el("tr");
        ["Bolt", "Design", "Shade lot", "Remaining", "Value", "Rack"].forEach(function (label, index) {
          headRow.appendChild(el("th", index === 3 || index === 4 ? "num" : null, label));
        });
        head.appendChild(headRow);
        table.appendChild(head);
        var tbody = el("tbody");
        body.pieces.forEach(function (row) {
          var tr = el("tr", "clickable remnant");
          tr.appendChild(tdText(row.code, "mono"));
          tr.appendChild(tdText(row.design));
          tr.appendChild(tdText(row.shadeLot));
          tr.appendChild(tdText(m(row.remainingMM), "num"));
          tr.appendChild(tdText(row.valueKnown ? body.currency + row.valueText : "—", "num"));
          tr.appendChild(tdText(row.rack || "—"));
          tr.addEventListener("click", function () { currentBolt = row.code; show("bolt"); });
          tbody.appendChild(tr);
        });
        table.appendChild(tbody);
        wrap.appendChild(table);
        box.appendChild(wrap);
      } else {
        box.appendChild(el("p", "empty", "No bolt on the register is at or under your remnant threshold."));
      }
      if (body.unknownCodes && body.unknownCodes.length) {
        var list = el("ul", "warnlist");
        list.appendChild(el("li", null, "These bolts could not be assessed because nobody has measured them: " +
          body.unknownCodes.join(", ") + ". Some of them may well be remnants; this list cannot say."));
        box.appendChild(list);
      }
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  function loadMovement() {
    api("/api/movement" + query({ asOf: asOf(), days: byId("move-days").value })).then(function (body) {
      var box = byId("movement");
      clear(box);
      if (!body.rows.length) {
        box.appendChild(el("p", "empty", "No bolt has been booked in yet."));
        return;
      }
      box.appendChild(el("p", "hint", "Taken from the cut entries' asserted event dates over the last " + body.windowDays +
        " days, not their recording times — a shop that writes up three days of cuts on a Friday would otherwise show a Friday spike. The stock column adds the dye lots together, because the question here is how much cloth of this design to buy, not whether one customer can be served from one lot."));
      var wrap = el("div", "tablewrap");
      var table = el("table", "breakdown board");
      var head = el("thead");
      var headRow = el("tr");
      ["Design", "Cut in window", "Cuts", "Stock (all lots)", "Lots", "Days of cover"].forEach(function (label, index) {
        headRow.appendChild(el("th", index === 0 ? null : "num", label));
      });
      head.appendChild(headRow);
      table.appendChild(head);
      var tbody = el("tbody");
      body.rows.forEach(function (row) {
        var tr = el("tr");
        tr.appendChild(tdText(row.design));
        tr.appendChild(tdText(m(row.cutMM), "num"));
        tr.appendChild(tdText(row.cutCount, "num"));
        tr.appendChild(tdText(m(row.stockMM), "num"));
        tr.appendChild(tdText(row.lots, "num"));
        tr.appendChild(tdText(row.coverKnown ? row.coverDays : "cannot be worked out", "num"));
        tbody.appendChild(tr);
        var noteRow = el("tr", "sub");
        var cell = el("td", null, row.note);
        cell.colSpan = 6;
        noteRow.appendChild(cell);
        tbody.appendChild(noteRow);
      });
      table.appendChild(tbody);
      wrap.appendChild(table);
      box.appendChild(wrap);
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  /* ---------- ledger and settings ---------- */

  function drawLedger(lines) {
    var tbody = byId("ledger-table").querySelector("tbody");
    clear(tbody);
    lines.forEach(function (line) {
      var tr = el("tr", (line.dead ? "dead " : "") + "clickable");
      tr.appendChild(tdText(line.seq, "num"));
      tr.appendChild(tdText(line.kindLabel));
      tr.appendChild(tdText(line.boltCode, "mono"));
      tr.appendChild(tdText(line.eventDate || "—"));
      tr.appendChild(tdText((line.recordedAt || "").slice(0, 16).replace("T", " ")));
      tr.appendChild(tdText(line.kind === "relocate" ? "—" : m(line.lengthMM || 0), "num"));
      tr.appendChild(tdText(detailOf(line)));
      tr.addEventListener("click", function () { currentBolt = line.boltCode; show("bolt"); });
      tbody.appendChild(tr);
    });
  }

  function saveSettings() {
    api("/api/settings", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        shopName: byId("s-name").value,
        place: byId("s-place").value,
        currency: byId("s-currency").value,
        remnantThresholdMetres: byId("s-remnant").value,
        movementWindowDays: parseInt(byId("s-window").value, 10) || 0,
        reverifyAfterDays: parseInt(byId("s-redays").value, 10) || 0,
        reverifyAfterCutMetres: byId("s-recut").value
      })
    }).then(function () {
      flash("Settings saved.", "ok");
      return loadState();
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  /* ---------- wiring ---------- */

  Array.prototype.forEach.call(document.querySelectorAll(".tabs button"), function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });

  byId("scan").addEventListener("keydown", function (event) {
    if (event.key !== "Enter") return;
    var code = byId("scan").value.trim();
    if (!code) return;
    byId("f-code").value = code;
    loadBolt(code);
    show("bolt");
    byId("scan").value = "";
  });

  byId("asof").addEventListener("change", loadState);
  byId("need-ask").addEventListener("click", askAvailability);
  byId("need-design").addEventListener("change", fillLots);
  byId("need-metres").addEventListener("keydown", function (event) {
    if (event.key === "Enter") askAvailability();
  });
  byId("kind").addEventListener("change", drawKindForm);
  byId("f-basis").addEventListener("change", drawKindForm);
  byId("f-lot").addEventListener("input", drawKindForm);
  byId("save-entry").addEventListener("click", saveEntry);
  byId("save-settings").addEventListener("click", saveSettings);
  byId("move-days").addEventListener("change", loadMovement);

  loadState();
})();
