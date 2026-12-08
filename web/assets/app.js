/* P3M VAT-Threshold Gross-Receipts Monitor — the local interface.
 *
 * Every rule lives in the Go package behind /api. This file reads the answers
 * and draws them; it works nothing out for itself, so there is no second copy
 * of the threshold test to drift out of step with the one that is tested. The
 * only arithmetic here is placing a bar on a gauge and writing centavos as
 * pesos.
 *
 * Everything is built with createElement and textContent rather than innerHTML:
 * an invoice number or a note is whatever the owner typed, and it goes into the
 * page as text and never as markup. */
(function () {
  "use strict";

  var SVG = "http://www.w3.org/2000/svg";
  var MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
  var LEVELS = { clear: "Clear", watch: "Watch", near: "Near", critical: "Critical", crossed: "Over the line" };
  var PAGE = 200; // ledger rows drawn before "show the whole ledger"

  var state = null;      // the last /api/state answer
  var editing = 0;       // id of the entry in the form, or 0 when adding
  var showAll = false;

  /* ---------- small helpers ---------- */

  function byId(id) { return document.getElementById(id); }

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function svg(tag, attrs) {
    var node = document.createElementNS(SVG, tag);
    Object.keys(attrs).forEach(function (key) { node.setAttribute(key, attrs[key]); });
    return node;
  }

  function clear(node) {
    while (node.firstChild) node.removeChild(node.firstChild);
    return node;
  }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  /* Centavos are whole numbers well inside what a double holds exactly, and
     they are only ever split into pesos and centavos here, never multiplied. */
  function pesos(centavos) {
    var negative = centavos < 0;
    var abs = Math.abs(centavos);
    var whole = String(Math.floor(abs / 100)).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
    var cents = String(abs % 100);
    if (cents.length < 2) cents = "0" + cents;
    return (negative ? "-" : "") + "₱" + whole + "." + cents;
  }

  function plain(centavos) { return pesos(centavos).replace(/[₱,]/g, ""); }

  function percent(bp) {
    var cents = String(bp % 100);
    if (cents.length < 2) cents = "0" + cents;
    return Math.floor(bp / 100) + "." + cents + "%";
  }

  function percentInput(bp) { return String(bp / 100); }

  function longDate(iso) {
    if (!iso) return "";
    var parts = iso.split("-");
    return Number(parts[2]) + " " + MONTHS[Number(parts[1]) - 1] + " " + parts[0];
  }

  function longMonth(label) {
    var parts = label.split("-");
    return MONTHS[Number(parts[1]) - 1] + " " + parts[0];
  }

  function api(method, path, body, raw) {
    var options = { method: method, headers: {} };
    if (raw !== undefined) {
      options.headers["Content-Type"] = "text/csv";
      options.body = raw;
    } else if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      }, function () {
        throw new Error("the tool returned " + response.status);
      });
    });
  }

  function fail(error) { flash(error.message || String(error), "bad"); }

  /* ---------- loading ---------- */

  function load() {
    var asOf = byId("asof").value;
    var path = "api/state" + (asOf ? "?asOf=" + encodeURIComponent(asOf) : "");
    return api("GET", path).then(function (answer) {
      state = answer;
      if (!byId("asof").value) byId("asof").value = answer.status.asOf;
      render();
    });
  }

  function render() {
    byId("data-file").textContent = state.dataFile.split(/[\\/]/).pop();
    byId("data-file-full").textContent = state.dataFile;
    renderAlerts();
    renderGauge(byId("gauge-rolling"), "Past twelve months — decides registration", state.status.rolling);
    renderGauge(byId("gauge-year"), "Calendar year " + state.status.asOf.slice(0, 4) + " to date", state.status.year);
    renderPace();
    renderMonths();
    renderEntries();
    renderShift();
    renderSettings();
    renderWarnings();
  }

  /* ---------- gauge panel ---------- */

  function renderAlerts() {
    var box = clear(byId("alerts"));
    state.status.alerts.forEach(function (alert) {
      var card = el("div", "alert " + alert.level);
      card.appendChild(el("h3", null, alert.title));
      card.appendChild(el("p", null, alert.text));
      box.appendChild(card);
    });
  }

  function renderGauge(card, title, gauge) {
    var threshold = state.status.thresholdCentavos;
    clear(card);
    card.appendChild(el("div", "k", title));
    card.appendChild(el("div", "window", longDate(gauge.from) + " to " + longDate(gauge.to)));
    card.appendChild(el("div", "v", pesos(gauge.totalCentavos)));
    var of = el("div", "of", percent(gauge.pctBp) + " of " + pesos(threshold) + " ");
    of.appendChild(el("span", "chip " + gauge.level, LEVELS[gauge.level]));
    card.appendChild(of);

    /* The bar runs a little past the threshold so the line always has room on
       both sides, and further when the total is already beyond it. */
    var total = Math.max(gauge.totalCentavos, 0);
    var scale = Math.max(threshold * 1.12, total * 1.04);
    function x(value) { return (value / scale * 1000).toFixed(1); }
    var picture = svg("svg", {
      "class": "gauge", viewBox: "0 0 1000 26", preserveAspectRatio: "none", role: "img",
      "aria-label": percent(gauge.pctBp) + " of the threshold"
    });
    picture.appendChild(svg("rect", { "class": "g-track", x: 0, y: 0, width: 1000, height: 26 }));
    picture.appendChild(svg("rect", { "class": "g-fill " + gauge.level, x: 0, y: 0, width: x(total), height: 26 }));
    state.status.tiersBp.forEach(function (tier) {
      var at = x(threshold * tier / 10000);
      picture.appendChild(svg("line", { "class": "g-tick", x1: at, x2: at, y1: 0, y2: 26 }));
    });
    var line = x(threshold);
    picture.appendChild(svg("line", { "class": "g-line", x1: line, x2: line, y1: 0, y2: 26 }));
    card.appendChild(picture);

    var legend = el("div", "legend");
    legend.appendChild(el("span", null, "alerts at " + state.status.tiersBp.map(percentShort).join(", ")));
    legend.appendChild(el("span", null, "solid line = " + pesos(threshold)));
    card.appendChild(legend);

    var list = el("dl");
    function row(term, value, className) {
      list.appendChild(el("dt", null, term));
      list.appendChild(el("dd", className, value));
    }
    if (gauge.headroomCentavos >= 0) row("Headroom before the line", pesos(gauge.headroomCentavos));
    else row("Over the line by", pesos(-gauge.headroomCentavos), "over");
    row("Exempt sales, left out", pesos(gauge.exemptCentavos));
    card.appendChild(list);
  }

  function percentShort(bp) { return (bp / 100) + "%"; }

  function fact(label, value, sub, level) {
    var box = el("div", "f" + (level ? " " + level : ""));
    box.appendChild(el("div", "l", label));
    box.appendChild(el("div", "n", value));
    if (sub) box.appendChild(el("div", "s", sub));
    return box;
  }

  function renderPace() {
    var box = clear(byId("pace"));
    var pace = state.status.pace;
    if (!pace.available) {
      box.appendChild(el("p", "empty", "A pace needs at least one complete calendar month of sales before the month you are looking at."));
      return;
    }
    var facts = el("div", "facts");
    facts.appendChild(fact("Average a month", pesos(pace.monthlyAverageCentavos),
      "over the last " + pace.months + " complete month" + (pace.months === 1 ? "" : "s")));
    facts.appendChild(fact("Twelve months at that pace", pesos(pace.next12Centavos),
      pace.next12Over ? "over the threshold" : "inside the threshold", pace.next12Over ? "amber" : "ok"));
    if (state.status.breach) {
      facts.appendChild(fact("Twelve-month total", "Already crossed", longDate(state.status.breach.date), "red"));
    } else {
      facts.appendChild(fact("Twelve-month total crosses", pace.rollingCross ? longMonth(pace.rollingCross) : "Not within 3 years",
        "if the pace holds", pace.rollingCross ? "amber" : "ok"));
    }
    facts.appendChild(fact("Calendar year would end at", pesos(pace.yearEndCentavos),
      pace.yearCross ? "passing the line in " + longMonth(pace.yearCross) : "", pace.yearCross ? "amber" : ""));
    box.appendChild(facts);
    box.appendChild(el("p", "hint", "An average carried forward, not a forecast: it knows nothing about your season, your order book or a price change."));
  }

  function renderMonths() {
    var body = clear(byId("months-table").querySelector("tbody"));
    state.status.months.forEach(function (month) {
      var row = el("tr");
      row.appendChild(el("td", null, longMonth(month.month)));
      row.appendChild(el("td", "num", pesos(month.countedCentavos)));
      row.appendChild(el("td", "num", pesos(month.exemptCentavos)));
      row.appendChild(el("td", "num", pesos(month.rollingCentavos)));
      var standing = el("td");
      standing.appendChild(el("span", "chip " + month.level, LEVELS[month.level]));
      row.appendChild(standing);
      body.appendChild(row);
    });
  }

  /* ---------- ledger panel ---------- */

  function renderEntries() {
    var body = clear(byId("entry-table").querySelector("tbody"));
    var entries = state.entries.slice().reverse(); // newest first
    var shown = showAll ? entries : entries.slice(0, PAGE);
    byId("entry-count").textContent = entries.length ? entries.length + (entries.length === 1 ? " entry" : " entries") : "";
    byId("entry-empty").hidden = entries.length > 0;
    byId("entry-table").hidden = entries.length === 0;
    byId("entry-more").hidden = showAll || entries.length <= PAGE;

    shown.forEach(function (entry) {
      var row = el("tr");
      if (entry.id === editing) row.className = "editing";
      else if (entry.date > state.status.asOf) row.className = "later";
      row.appendChild(el("td", "mono", entry.date));
      row.appendChild(el("td", "num" + (entry.amountCentavos < 0 ? " neg" : ""), pesos(entry.amountCentavos)));
      var counts = el("td");
      counts.appendChild(el("span", "chip plain", entry.class === "exempt" ? "exempt" : "counts"));
      row.appendChild(counts);
      row.appendChild(el("td", "mono", entry.ref));
      row.appendChild(el("td", null, entry.note));
      row.appendChild(el("td", null, entry.source));
      var acts = el("td", "acts");
      var edit = el("button", null, "Edit");
      edit.type = "button";
      edit.addEventListener("click", function () { startEdit(entry); });
      var remove = el("button", "danger", "Delete");
      remove.type = "button";
      remove.addEventListener("click", function () { removeEntry(entry); });
      acts.appendChild(edit);
      acts.appendChild(remove);
      row.appendChild(acts);
      body.appendChild(row);
    });
  }

  function startEdit(entry) {
    editing = entry.id;
    byId("e-date").value = entry.date;
    byId("e-amount").value = plain(entry.amountCentavos);
    byId("e-class").value = entry.class;
    byId("e-ref").value = entry.ref;
    byId("e-note").value = entry.note;
    byId("e-source").value = entry.source;
    byId("entry-heading").textContent = "Edit the sale of " + longDate(entry.date);
    byId("entry-save").textContent = "Save the change";
    byId("entry-cancel").hidden = false;
    renderEntries();
    byId("entry-heading").scrollIntoView({ block: "start" });
    byId("e-amount").focus();
  }

  function stopEdit(keepDate) {
    editing = 0;
    var date = byId("e-date").value;
    byId("entry-form").reset();
    byId("e-date").value = keepDate ? date : state.today;
    byId("entry-heading").textContent = "Add a sale";
    byId("entry-save").textContent = "Add to ledger";
    byId("entry-cancel").hidden = true;
  }

  function saveEntry(event) {
    event.preventDefault();
    var body = {
      date: byId("e-date").value,
      amount: byId("e-amount").value,
      "class": byId("e-class").value,
      ref: byId("e-ref").value,
      note: byId("e-note").value,
      source: byId("e-source").value
    };
    var wasEditing = editing;
    if (wasEditing) body.id = wasEditing;
    api(wasEditing ? "PUT" : "POST", "api/entry", body).then(function (saved) {
      stopEdit(true); // the next invoice is usually the same day
      flash((wasEditing ? "Changed: " : "Added: ") + pesos(saved.amountCentavos) + " on " + longDate(saved.date) + ".", "ok");
      return load();
    }).then(function () { byId("e-amount").focus(); }).catch(fail);
  }

  function removeEntry(entry) {
    if (!window.confirm("Delete the entry of " + pesos(entry.amountCentavos) + " on " + longDate(entry.date) + "?")) return;
    api("DELETE", "api/entry?id=" + entry.id).then(function () {
      if (editing === entry.id) stopEdit(false);
      flash("Deleted.", "ok");
      return load();
    }).catch(fail);
  }

  /* ---------- import ---------- */

  function runImport() {
    var file = byId("import-file").files[0];
    var mode = byId("import-mode").value;
    if (!file) { flash("Choose a CSV file first.", "bad"); return; }
    if (mode === "replace" && !window.confirm("Replace every entry in the ledger with the contents of " + file.name + "?")) return;
    file.text().then(function (text) {
      return api("POST", "api/receipts.csv?mode=" + mode, undefined, text);
    }).then(function (report) {
      var box = clear(byId("import-report"));
      var summary = report.added + " added";
      if (report.duplicates) summary += ", " + report.duplicates + " already in the ledger and skipped";
      if (report.warnings.length) summary += ", " + report.warnings.length + " row" + (report.warnings.length === 1 ? "" : "s") + " could not be read";
      summary += ". The ledger now holds " + report.entries + ".";
      box.appendChild(el("p", "hint", summary));
      if (report.warnings.length) {
        var list = el("ul", "warn-list");
        report.warnings.forEach(function (warning) { list.appendChild(el("li", null, warning)); });
        box.appendChild(list);
      }
      byId("import-file").value = "";
      flash("Imported " + report.added + (report.added === 1 ? " entry." : " entries."), "ok");
      return load();
    }).catch(fail);
  }

  /* ---------- shift to VAT ---------- */

  function renderShift() {
    var status = state.status;
    var box = clear(byId("shift-summary"));
    var facts = el("div", "facts");
    if (status.breach) {
      var breach = status.breach;
      facts.appendChild(fact("Threshold crossed on", longDate(breach.date), "twelve-month total " + pesos(breach.totalCentavos), "red"));
      facts.appendChild(fact("VAT applies from", longDate(breach.liableFrom), "first day of the next month — check current rules"));
      var left = breach.daysLeft;
      var when = left > 0 ? left + " day" + (left === 1 ? "" : "s") + " left" : left === 0 ? "today" : (-left) + " day" + (left === -1 ? "" : "s") + " overdue";
      facts.appendChild(fact("Update registration by", longDate(breach.registerBy),
        status.registered ? "registered from " + longDate(status.registeredFrom) : when + " — check current rules",
        status.registered ? "ok" : left < 0 ? "red" : "amber"));
      if (status.exposure) {
        facts.appendChild(fact("VAT on sales while unregistered", pesos(status.exposure.onTopCentavos),
          "on " + pesos(status.exposure.salesCentavos) + " since " + longDate(status.exposure.from) + "; " +
          pesos(status.exposure.inclusiveCentavos) + " if treated as VAT-inclusive. Tax only, before penalties.", "red"));
      }
      box.appendChild(facts);
    } else {
      box.appendChild(el("p", "hint", status.registered
        ? "You have recorded VAT registration from " + longDate(status.registeredFrom) + ". The checklist is here if you are still working through the changeover."
        : "You have not crossed the threshold as of " + longDate(status.asOf) + ". The checklist below is what the changeover involves, so nothing in it is a surprise if you do — or if you choose to register voluntarily."));
    }

    var list = clear(byId("shift-list"));
    var done = 0;
    state.checklist.forEach(function (item) {
      if (item.done) done++;
      var row = el("li", item.done ? "done" : null);
      var label = el("label");
      var tick = el("input");
      tick.type = "checkbox";
      tick.checked = item.done;
      tick.addEventListener("change", function () {
        api("PUT", "api/checklist", { key: item.key, done: tick.checked }).then(load).catch(function (error) {
          tick.checked = !tick.checked;
          fail(error);
        });
      });
      var text = el("span");
      var title = el("span", "t", item.title);
      text.appendChild(title);
      text.appendChild(el("span", "basis " + item.basis, item.basis === "code" ? "Tax Code" : item.basis === "bir" ? "BIR" : "practice"));
      text.appendChild(el("span", "d", item.detail));
      if (item.cite) text.appendChild(el("span", "c", item.cite));
      label.appendChild(tick);
      label.appendChild(text);
      row.appendChild(label);
      list.appendChild(row);
    });
    var business = state.settings.business ? state.settings.business + " · " : "";
    byId("shift-count").textContent = business + done + " of " + state.checklist.length + " done";
  }

  /* ---------- settings ---------- */

  function fillSettings(settings) {
    byId("s-business").value = settings.business || "";
    byId("s-threshold").value = plain(settings.thresholdCentavos);
    byId("s-rate").value = percentInput(settings.vatRateBp);
    byId("s-tier1").value = percentInput(settings.tiersBp[0]);
    byId("s-tier2").value = percentInput(settings.tiersBp[1]);
    byId("s-tier3").value = percentInput(settings.tiersBp[2]);
    selectValue(byId("s-deadline"), settings.deadlineMonthsAfter, " months after the crossing");
    selectValue(byId("s-pace"), settings.paceMonths, " months");
    byId("s-registered").value = settings.vatRegisteredFrom || "";
  }

  /* A data file edited by hand can hold a value the menu does not list; add it
     rather than silently showing a different one. */
  function selectValue(select, value, suffix) {
    var wanted = String(value);
    var found = Array.prototype.some.call(select.options, function (option) { return option.value === wanted; });
    if (!found) {
      var option = el("option", null, wanted + suffix);
      option.value = wanted;
      select.appendChild(option);
    }
    select.value = wanted;
  }

  var settingsDrawn = false;
  function renderSettings() {
    // Drawn once and after each save, so a reload elsewhere on the page does
    // not wipe what is being typed into the form.
    if (settingsDrawn) return;
    settingsDrawn = true;
    fillSettings(state.settings);
  }

  function saveSettings(event) {
    event.preventDefault();
    api("PUT", "api/settings", {
      business: byId("s-business").value,
      threshold: byId("s-threshold").value,
      vatRatePct: byId("s-rate").value,
      tiersPct: [byId("s-tier1").value, byId("s-tier2").value, byId("s-tier3").value],
      paceMonths: Number(byId("s-pace").value),
      deadlineMonthsAfter: Number(byId("s-deadline").value),
      vatRegisteredFrom: byId("s-registered").value
    }).then(function () {
      settingsDrawn = false;
      flash("Settings saved.", "ok");
      return load();
    }).catch(fail);
  }

  function renderWarnings() {
    var box = clear(byId("load-warnings"));
    if (!state.warnings.length) return;
    box.appendChild(el("h3", "sub", "Repaired when the data file was loaded"));
    var list = el("ul");
    state.warnings.forEach(function (warning) { list.appendChild(el("li", null, warning)); });
    box.appendChild(list);
  }

  /* ---------- wiring ---------- */

  function showTab(name) {
    Array.prototype.forEach.call(document.querySelectorAll(".tabs button"), function (button) {
      button.setAttribute("aria-pressed", button.getAttribute("data-tab") === name ? "true" : "false");
    });
    Array.prototype.forEach.call(document.querySelectorAll(".panel"), function (panel) {
      panel.hidden = panel.id !== "panel-" + name;
    });
    flash("");
  }

  Array.prototype.forEach.call(document.querySelectorAll(".tabs button"), function (button) {
    button.addEventListener("click", function () { showTab(button.getAttribute("data-tab")); });
  });
  byId("asof").addEventListener("change", function () { load().catch(fail); });
  byId("asof-today").addEventListener("click", function () {
    byId("asof").value = "";
    load().catch(fail);
  });
  byId("entry-form").addEventListener("submit", saveEntry);
  byId("entry-cancel").addEventListener("click", function () { stopEdit(false); renderEntries(); });
  byId("entry-more").addEventListener("click", function () { showAll = true; renderEntries(); });
  byId("import-run").addEventListener("click", runImport);
  byId("shift-print").addEventListener("click", function () { window.print(); });
  byId("settings-form").addEventListener("submit", saveSettings);
  byId("settings-defaults").addEventListener("click", function () {
    var defaults = JSON.parse(JSON.stringify(state.defaults));
    defaults.business = byId("s-business").value;
    defaults.vatRegisteredFrom = byId("s-registered").value;
    fillSettings(defaults);
    flash("Defaults filled in — save to keep them.");
  });

  load().then(function () { byId("e-date").value = state.today; }).catch(fail);
})();
