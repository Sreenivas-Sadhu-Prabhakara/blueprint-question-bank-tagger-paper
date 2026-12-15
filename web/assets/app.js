/* Blueprint question bank and paper generator — the local interface.
 *
 * Every rule lives in the Go package behind /api: the tagging, the blueprint
 * satisfaction, the shuffle, the answer key. This file reads the answers and
 * draws them. It works nothing out for itself, so there is no second copy of
 * the key derivation or the shortfall diagnosis to drift out of step with the
 * one that is tested.
 *
 * Everything is built with createElement and textContent rather than innerHTML:
 * a question stem is whatever a teacher typed, and it goes into the page as
 * text and never as markup. */
(function () {
  "use strict";

  /* ---------- small helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) {
    while (node.firstChild) node.removeChild(node.firstChild);
  }

  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message;
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function api(method, path, body, raw) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = raw ? "text/csv" : "application/json";
      options.body = raw ? body : JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      var type = response.headers.get("Content-Type") || "";
      if (type.indexOf("application/json") < 0) {
        if (!response.ok) throw new Error("the tool returned " + response.status);
        return response.text();
      }
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function fillSelect(select, options, keepValue) {
    var previous = keepValue ? select.value : null;
    clear(select);
    options.forEach(function (option) {
      var node = document.createElement("option");
      node.value = option[0];
      node.textContent = option[1];
      select.appendChild(node);
    });
    if (previous !== null) {
      for (var i = 0; i < select.options.length; i++) {
        if (select.options[i].value === previous) { select.value = previous; return; }
      }
    }
  }

  function chip(text, tone) {
    return el("span", tone ? "chip " + tone : "chip", text);
  }

  function letterAt(position) { return String.fromCharCode(65 + position); }

  /* ---------- state the page keeps ---------- */

  var state = null;      // the last /api/state payload
  var questions = [];    // the last /api/questions payload
  var editing = null;    // the question in the editor, or null for a new one
  var optionDraft = [];  // {id, text, correct} rows in the editor
  var cellDraft = [];    // the blueprint lines
  var preview = null;    // the last generated preview, before saving

  function labelOf(list, value) {
    for (var i = 0; i < list.length; i++) {
      if (list[i].value === value) return list[i].label;
    }
    return value || "(not tagged)";
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function showTab(name) {
    tabs.forEach(function (button) {
      var on = button.getAttribute("data-tab") === name;
      button.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + button.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
  }
  tabs.forEach(function (button) {
    button.addEventListener("click", function () { showTab(button.getAttribute("data-tab")); });
  });

  /* ---------- the counts strip ---------- */

  function drawStats() {
    var box = byId("stats");
    clear(box);
    var stats = state.stats;
    [
      ["Ready to use", stats.usable, stats.usable ? "good" : "warn"],
      ["Need tagging", stats.untagged, stats.untagged ? "warn" : "flat"],
      ["Retired", stats.retired, "flat"],
      ["Topics", stats.topics, "flat"],
      ["Papers generated", stats.papers, "flat"]
    ].forEach(function (entry) {
      var card = el("div", "c " + entry[2]);
      card.appendChild(el("div", "n", entry[1]));
      card.appendChild(el("div", "l", entry[0]));
      box.appendChild(card);
    });

    var banner = byId("untagged-banner");
    clear(banner);
    if (state.untagged.length) {
      banner.appendChild(el("strong", null, state.untagged.length + " question(s) cannot be put on any paper."));
      banner.appendChild(document.createTextNode(
        " They are missing a topic, a difficulty or a Bloom's level. A blueprint will never draw on them — not even a line that asks for any topic — so they contribute nothing until they are tagged."));
      var jump = el("button", null, "Show them");
      jump.type = "button";
      jump.addEventListener("click", function () {
        showTab("bank");
        byId("f-state").value = "untagged";
        drawBank();
      });
      banner.appendChild(jump);
      banner.hidden = false;
    } else {
      banner.hidden = true;
    }
  }

  /* ---------- the bank listing ---------- */

  function drawFilters() {
    var topics = [["", "Every topic"]];
    state.topics.forEach(function (topic) { topics.push([topic, topic]); });
    fillSelect(byId("f-topic"), topics, true);

    var difficulties = [["", "Any difficulty"]];
    state.vocabulary.difficulties.forEach(function (d) { difficulties.push([d.value, d.label]); });
    fillSelect(byId("f-difficulty"), difficulties, true);

    var blooms = [["", "Any level"]];
    state.vocabulary.blooms.forEach(function (b) { blooms.push([b.value, b.label]); });
    fillSelect(byId("f-bloom"), blooms, true);

    var list = byId("topic-list");
    clear(list);
    state.topics.forEach(function (topic) {
      var option = document.createElement("option");
      option.value = topic;
      list.appendChild(option);
    });

    var saved = byId("blueprint-list");
    clear(saved);
    state.blueprints.forEach(function (bp) {
      var option = document.createElement("option");
      option.value = bp.name;
      saved.appendChild(option);
    });
  }

  function matchesFilters(row) {
    var topic = byId("f-topic").value;
    var difficulty = byId("f-difficulty").value;
    var bloom = byId("f-bloom").value;
    var show = byId("f-state").value;
    var text = byId("f-text").value.trim().toLowerCase();

    if (topic && row.topic !== topic) return false;
    if (difficulty && row.difficulty !== difficulty) return false;
    if (bloom && row.bloom !== bloom) return false;
    if (show === "usable" && !row.usable) return false;
    if (show === "untagged" && (row.gaps.length === 0 || row.retired)) return false;
    if (show === "retired" && !row.retired) return false;
    if (show === "unused" && row.lastUsed && row.lastUsed.papers > 0) return false;
    if (text) {
      var haystack = row.stem.toLowerCase();
      (row.options || []).forEach(function (o) { haystack += " " + o.text.toLowerCase(); });
      if (haystack.indexOf(text) < 0) return false;
    }
    return true;
  }

  function questionCard(row) {
    var card = el("article", "qcard " + (row.retired ? "retired" : row.usable ? "ready" : "needs"));

    var top = el("div", "top");
    top.appendChild(el("span", "qid", row.id));
    if (row.retired) top.appendChild(chip("retired", "warn"));
    if (row.gaps.length) top.appendChild(chip("needs " + row.gaps.join(", "), "warn"));
    card.appendChild(top);

    card.appendChild(el("p", "stem", row.stem));

    if (row.options && row.options.length) {
      var list = el("ol", "opts");
      row.options.forEach(function (option, at) {
        var item = el("li", option.correct ? "right" : null);
        item.appendChild(el("span", "l", letterAt(at)));
        item.appendChild(document.createTextNode(option.text));
        list.appendChild(item);
      });
      card.appendChild(list);
    } else if (row.modelAnswer) {
      card.appendChild(el("p", "model", "Model answer: " + row.modelAnswer));
    }

    var meta = el("div", "meta");
    meta.appendChild(chip(row.topic || "no topic", row.topic ? "tool" : "warn"));
    meta.appendChild(chip(labelOf(state.vocabulary.difficulties, row.difficulty), row.difficulty ? null : "warn"));
    meta.appendChild(chip(labelOf(state.vocabulary.blooms, row.bloom), row.bloom ? null : "warn"));
    meta.appendChild(chip(row.marks + (row.marks === 1 ? " mark" : " marks")));
    if (row.type !== "single") meta.appendChild(chip(labelOf(state.vocabulary.types, row.type)));
    if (row.noShuffle) meta.appendChild(chip("options fixed"));
    if (row.lastUsed && row.lastUsed.papers > 0) {
      meta.appendChild(chip("last on " + (row.lastUsed.code || row.lastUsed.lastID) +
        (row.lastUsed.lastSat ? " · " + row.lastUsed.lastSat : "")));
    } else {
      meta.appendChild(chip("never used", "ok"));
    }
    if (row.source) meta.appendChild(chip(row.source));

    var acts = el("div", "acts");
    var edit = el("button", null, "Edit");
    edit.type = "button";
    edit.addEventListener("click", function () { loadIntoEditor(row); });
    acts.appendChild(edit);
    var retire = el("button", row.retired ? null : "danger", row.retired ? "Bring back" : "Retire");
    retire.type = "button";
    retire.addEventListener("click", function () {
      api("POST", "api/question/retire?id=" + encodeURIComponent(row.id) + "&retired=" + (row.retired ? "false" : "true"))
        .then(function () {
          flash(row.retired ? row.id + " is back in circulation." : row.id + " is retired. It stays in the bank and every paper that used it still reprints.", "ok");
          return refresh();
        }).catch(fail);
    });
    acts.appendChild(retire);
    meta.appendChild(acts);
    card.appendChild(meta);
    return card;
  }

  function drawBank() {
    var box = byId("bank-list");
    clear(box);
    var shown = 0;
    questions.forEach(function (row) {
      if (!matchesFilters(row)) return;
      shown++;
      box.appendChild(questionCard(row));
    });
    byId("bank-empty").hidden = questions.length > 0;
    byId("bank-showing").textContent = questions.length
      ? "Showing " + shown + " of " + questions.length + " question(s)."
      : "";
  }

  function drawGrid() {
    var body = byId("grid-table").querySelector("tbody");
    clear(body);
    state.grid.forEach(function (row) {
      var tr = document.createElement("tr");
      tr.appendChild(el("td", null, row.topic));
      tr.appendChild(el("td", null, labelOf(state.vocabulary.difficulties, row.difficulty)));
      tr.appendChild(el("td", null, labelOf(state.vocabulary.blooms, row.bloom)));
      tr.appendChild(el("td", "num", row.questions));
      body.appendChild(tr);
    });
    byId("grid-table").hidden = state.grid.length === 0;
    byId("grid-empty").hidden = state.grid.length > 0;
  }

  ["f-topic", "f-difficulty", "f-bloom", "f-state"].forEach(function (id) {
    byId(id).addEventListener("change", drawBank);
  });
  byId("f-text").addEventListener("input", drawBank);

  /* ---------- the question editor ---------- */

  function drawOptionDraft() {
    var box = byId("q-options");
    clear(box);
    optionDraft.forEach(function (option, at) {
      var row = el("div", option.correct ? "optrow correct" : "optrow");

      var tick = el("label", "tick");
      var check = document.createElement("input");
      check.type = "checkbox";
      check.checked = !!option.correct;
      check.addEventListener("change", function () {
        option.correct = check.checked;
        // A single-answer question has exactly one: ticking another clears the
        // rest, so the form cannot produce a question the tool would refuse.
        if (check.checked && byId("q-type").value === "single") {
          optionDraft.forEach(function (other) { if (other !== option) other.correct = false; });
        }
        drawOptionDraft();
      });
      tick.appendChild(check);
      tick.appendChild(document.createTextNode("correct"));
      row.appendChild(tick);

      row.appendChild(el("span", "letter", letterAt(at)));

      var text = document.createElement("input");
      text.type = "text";
      text.value = option.text;
      text.placeholder = "the text of option " + letterAt(at);
      text.addEventListener("input", function () { option.text = text.value; });
      row.appendChild(text);

      var remove = el("button", null, "Remove");
      remove.type = "button";
      remove.addEventListener("click", function () {
        optionDraft.splice(at, 1);
        drawOptionDraft();
      });
      row.appendChild(remove);
      box.appendChild(row);
    });
  }

  function typeChanged() {
    var isShort = byId("q-type").value === "short";
    byId("q-options-block").hidden = isShort;
    byId("q-model-block").hidden = !isShort;
  }

  function clearEditor() {
    editing = null;
    byId("editor-heading").textContent = "Add a question";
    byId("q-stem").value = "";
    byId("q-topic").value = "";
    byId("q-marks").value = "1";
    byId("q-source").value = "";
    byId("q-notes").value = "";
    byId("q-model").value = "";
    byId("q-noshuffle").checked = false;
    byId("q-type").value = "single";
    byId("q-difficulty").value = "";
    byId("q-bloom").value = "";
    optionDraft = [
      { id: "", text: "", correct: true },
      { id: "", text: "", correct: false },
      { id: "", text: "", correct: false },
      { id: "", text: "", correct: false }
    ];
    drawOptionDraft();
    typeChanged();
  }

  function loadIntoEditor(row) {
    editing = row.id;
    byId("editor-heading").textContent = "Edit " + row.id;
    byId("q-stem").value = row.stem;
    byId("q-topic").value = row.topic || "";
    byId("q-marks").value = row.marks;
    byId("q-source").value = row.source || "";
    byId("q-notes").value = row.notes || "";
    byId("q-model").value = row.modelAnswer || "";
    byId("q-noshuffle").checked = !!row.noShuffle;
    byId("q-type").value = row.type;
    byId("q-difficulty").value = row.difficulty || "";
    byId("q-bloom").value = row.bloom || "";
    optionDraft = (row.options || []).map(function (o) {
      // The id travels with the option: it is what the answer key points at,
      // and editing the text of an option must not break a past paper's key.
      return { id: o.id, text: o.text, correct: !!o.correct };
    });
    if (!optionDraft.length) optionDraft = [{ id: "", text: "", correct: true }, { id: "", text: "", correct: false }];
    drawOptionDraft();
    typeChanged();
    showTab("editor");
  }

  function editorPayload() {
    var type = byId("q-type").value;
    var payload = {
      id: editing || "",
      stem: byId("q-stem").value,
      type: type,
      topic: byId("q-topic").value,
      difficulty: byId("q-difficulty").value,
      bloom: byId("q-bloom").value,
      marks: Number(byId("q-marks").value) || 0,
      source: byId("q-source").value,
      notes: byId("q-notes").value
    };
    if (type === "short") {
      payload.modelAnswer = byId("q-model").value;
      return payload;
    }
    payload.noShuffle = byId("q-noshuffle").checked;
    payload.options = optionDraft
      .filter(function (o) { return o.text.trim() !== ""; })
      .map(function (o) { return { id: o.id || "", text: o.text, correct: !!o.correct }; });
    return payload;
  }

  byId("q-type").addEventListener("change", typeChanged);
  byId("q-add-option").addEventListener("click", function () {
    optionDraft.push({ id: "", text: "", correct: false });
    drawOptionDraft();
  });
  byId("q-clear").addEventListener("click", clearEditor);
  byId("q-save").addEventListener("click", function () {
    api("PUT", "api/question", editorPayload())
      .then(function (saved) {
        flash("Saved as " + saved.id + ".", "ok");
        clearEditor();
        return refresh();
      })
      .catch(fail);
  });

  /* ---------- the blueprint ---------- */

  // fitsInBank counts the questions a line could draw on. It is an indication
  // for writing a blueprint; the authoritative answer, with its diagnosis, is
  // the shortfall report the generator returns.
  function fitsInBank(cell) {
    var count = 0;
    questions.forEach(function (row) {
      if (!row.usable) return;
      if (cell.topic && row.topic !== cell.topic) return;
      if (cell.difficulty && row.difficulty !== cell.difficulty) return;
      if (cell.bloom && row.bloom !== cell.bloom) return;
      count++;
    });
    return count;
  }

  function drawCells() {
    var box = byId("bp-cells");
    clear(box);
    cellDraft.forEach(function (cell, at) {
      var row = el("div", "cellrow");

      function field(labelText, control) {
        var wrap = el("div", "field");
        var label = el("label", null, labelText);
        wrap.appendChild(label);
        wrap.appendChild(control);
        return wrap;
      }

      var topic = document.createElement("select");
      var topicOptions = [["", "Any topic"]];
      state.topics.forEach(function (t) { topicOptions.push([t, t]); });
      // A topic that was typed into a saved blueprint but has since left the
      // bank must still show, or the line would silently change meaning.
      if (cell.topic && state.topics.indexOf(cell.topic) < 0) topicOptions.push([cell.topic, cell.topic + " (not in the bank)"]);
      fillSelect(topic, topicOptions);
      topic.value = cell.topic || "";
      topic.addEventListener("change", function () { cell.topic = topic.value; drawCells(); });
      row.appendChild(field("Topic", topic));

      var difficulty = document.createElement("select");
      var ds = [["", "Any difficulty"]];
      state.vocabulary.difficulties.forEach(function (d) { ds.push([d.value, d.label]); });
      fillSelect(difficulty, ds);
      difficulty.value = cell.difficulty || "";
      difficulty.addEventListener("change", function () { cell.difficulty = difficulty.value; drawCells(); });
      row.appendChild(field("Difficulty", difficulty));

      var bloom = document.createElement("select");
      var bs = [["", "Any level"]];
      state.vocabulary.blooms.forEach(function (b) { bs.push([b.value, b.label]); });
      fillSelect(bloom, bs);
      bloom.value = cell.bloom || "";
      bloom.addEventListener("change", function () { cell.bloom = bloom.value; drawCells(); });
      row.appendChild(field("Bloom's level", bloom));

      var count = document.createElement("input");
      count.type = "number";
      count.min = "1";
      count.max = String(state.maxPaperQuestions);
      count.step = "1";
      count.value = cell.count;
      count.addEventListener("input", function () { cell.count = Number(count.value) || 0; drawCells(); });
      row.appendChild(field("How many", count));

      var remove = el("button", null, "Remove");
      remove.type = "button";
      remove.addEventListener("click", function () { cellDraft.splice(at, 1); drawCells(); });
      row.appendChild(remove);

      var fits = fitsInBank(cell);
      var held = el("p", fits < cell.count ? "held thin" : "held",
        "the bank holds " + fits + " fully tagged question(s) that fit this line");
      row.appendChild(held);

      box.appendChild(row);
    });

    var total = 0;
    cellDraft.forEach(function (cell) { total += Number(cell.count) || 0; });
    byId("bp-total").textContent = cellDraft.length
      ? "This blueprint asks for " + total + " question(s) across " + cellDraft.length + " line(s)."
      : "Add at least one line.";
    byId("bp-delete").hidden = !byId("bp-name").value.trim() ||
      !state.blueprints.some(function (bp) { return bp.name.toLowerCase() === byId("bp-name").value.trim().toLowerCase(); });
  }

  function blueprintPayload() {
    var instructions = byId("bp-instructions").value.split("\n").map(function (line) { return line.trim(); })
      .filter(function (line) { return line !== ""; });
    return {
      name: byId("bp-name").value,
      title: byId("bp-title").value,
      subtitle: byId("bp-subtitle").value,
      durationMinutes: Number(byId("bp-duration").value) || 0,
      instructions: instructions,
      cells: cellDraft.map(function (cell) {
        return { topic: cell.topic || "", difficulty: cell.difficulty || "", bloom: cell.bloom || "", count: Number(cell.count) || 0 };
      })
    };
  }

  function loadBlueprint(bp) {
    byId("bp-name").value = bp.name || "";
    byId("bp-title").value = bp.title || "";
    byId("bp-subtitle").value = bp.subtitle || "";
    byId("bp-duration").value = bp.durationMinutes || "";
    byId("bp-instructions").value = (bp.instructions || []).join("\n");
    cellDraft = (bp.cells || []).map(function (cell) {
      return { topic: cell.topic || "", difficulty: cell.difficulty || "", bloom: cell.bloom || "", count: cell.count };
    });
    if (!cellDraft.length) cellDraft = [{ topic: "", difficulty: "", bloom: "", count: 5 }];
    drawCells();
  }

  byId("bp-add-cell").addEventListener("click", function () {
    cellDraft.push({ topic: "", difficulty: "", bloom: "", count: 5 });
    drawCells();
  });
  byId("bp-name").addEventListener("change", function () {
    var name = byId("bp-name").value.trim().toLowerCase();
    for (var i = 0; i < state.blueprints.length; i++) {
      if (state.blueprints[i].name.toLowerCase() === name) {
        loadBlueprint(state.blueprints[i]);
        flash("Loaded the saved blueprint “" + state.blueprints[i].name + "”.", "ok");
        return;
      }
    }
    drawCells();
  });
  byId("bp-save").addEventListener("click", function () {
    api("PUT", "api/blueprint", blueprintPayload())
      .then(function (fresh) {
        state = fresh;
        flash("Blueprint saved.", "ok");
        drawFilters();
        drawCells();
      })
      .catch(fail);
  });
  byId("bp-delete").addEventListener("click", function () {
    api("DELETE", "api/blueprint?name=" + encodeURIComponent(byId("bp-name").value.trim()))
      .then(function () { flash("The saved blueprint is gone. Every paper keeps its own copy of the blueprint it was built to.", "ok"); return refresh(); })
      .catch(fail);
  });

  /* ---------- generating ---------- */

  function generateRequest(accept) {
    return {
      blueprint: blueprintPayload(),
      seed: Number(byId("g-seed").value) || 0,
      excludeRecent: Number(byId("g-exclude").value) || 0,
      shuffleOptions: byId("g-shuffle-options").checked,
      shuffleQuestions: byId("g-shuffle-questions").checked,
      code: byId("g-code").value,
      batch: byId("g-batch").value,
      satOn: byId("g-saton").value,
      acceptShortfall: !!accept
    };
  }

  function drawResult(result) {
    var box = byId("g-result");
    clear(box);
    var paper = result.paper;
    var complete = !paper.shortfalls || paper.shortfalls.length === 0;

    var verdict = el("div", "verdict " + (complete ? "yes" : "no"));
    verdict.appendChild(el("div", "k", result.saved ? "Paper " + paper.id + (paper.code ? " · " + paper.code : "") : "Preview, not yet saved"));
    verdict.appendChild(el("div", "v", complete
      ? "The blueprint is met in full"
      : "Short of the blueprint on " + paper.shortfalls.length + " line(s)"));
    verdict.appendChild(el("p", "sub", paper.items.length + " question(s) · " +
      paper.items.reduce(function (sum, item) { return sum + item.marks; }, 0) + " marks · seed " + paper.seed +
      " · bank fingerprint " + paper.bankFingerprint));
    (paper.warnings || []).forEach(function (warning) {
      verdict.appendChild(el("p", "warnline", warning));
    });
    if (result.keyBroken && result.keyBroken.length) {
      result.keyBroken.forEach(function (problem) { verdict.appendChild(el("p", "warnline", problem)); });
    }
    box.appendChild(verdict);

    if (!complete) {
      box.appendChild(el("h3", "sub", "Exactly what is short, and why"));
      var wrap = el("div", "tablewrap");
      var table = el("table", "breakdown");
      table.id = "shortfall-table";
      var head = document.createElement("thead");
      var headRow = document.createElement("tr");
      ["Blueprint line", "Wanted", "Got", "Short", "In the bank", "Held back", "Why"].forEach(function (name, at) {
        headRow.appendChild(el("th", at >= 1 && at <= 5 ? "num" : null, name));
      });
      head.appendChild(headRow);
      table.appendChild(head);
      var body = document.createElement("tbody");
      paper.shortfalls.forEach(function (s) {
        var tr = document.createElement("tr");
        tr.appendChild(el("td", null, describeCell(s.cell)));
        tr.appendChild(el("td", "num", s.required));
        tr.appendChild(el("td", "num", s.filled));
        tr.appendChild(el("td", "num short", s.short));
        tr.appendChild(el("td", "num", s.matching));
        tr.appendChild(el("td", "num", s.excluded));
        tr.appendChild(el("td", "why", s.reason));
        body.appendChild(tr);
      });
      table.appendChild(body);
      wrap.appendChild(table);
      box.appendChild(wrap);

      if (!result.saved) {
        var toggles = el("div", "toggles");
        var label = document.createElement("label");
        var accept = document.createElement("input");
        accept.type = "checkbox";
        accept.id = "g-accept";
        accept.addEventListener("change", function () { byId("g-save").disabled = !accept.checked; });
        label.appendChild(accept);
        label.appendChild(document.createTextNode(
          "I have read the lines above and accept this paper as incomplete. It will print stamped INCOMPLETE, with every short line named on the candidate's copy."));
        toggles.appendChild(label);
        box.appendChild(toggles);
      }
    }

    // What the paper actually covers, which is how the blueprint is checked.
    box.appendChild(el("h3", "sub", "What this paper covers"));
    var coverWrap = el("div", "tablewrap");
    var coverTable = el("table", "breakdown");
    var coverHead = document.createElement("thead");
    var coverHeadRow = document.createElement("tr");
    ["Topic", "Difficulty", "Bloom's level", "Questions", "Marks"].forEach(function (name, at) {
      coverHeadRow.appendChild(el("th", at >= 3 ? "num" : null, name));
    });
    coverHead.appendChild(coverHeadRow);
    coverTable.appendChild(coverHead);
    var coverBody = document.createElement("tbody");
    (result.coverage || []).forEach(function (row) {
      var tr = document.createElement("tr");
      tr.appendChild(el("td", null, row.topic));
      tr.appendChild(el("td", null, labelOf(state.vocabulary.difficulties, row.difficulty)));
      tr.appendChild(el("td", null, labelOf(state.vocabulary.blooms, row.bloom)));
      tr.appendChild(el("td", "num", row.questions));
      tr.appendChild(el("td", "num", row.marks));
      coverBody.appendChild(tr);
    });
    coverTable.appendChild(coverBody);
    coverWrap.appendChild(coverTable);
    box.appendChild(coverWrap);

    // The questions and their key — the operator's view. Nothing here is what
    // a candidate is handed; the printed paper is built from its own type.
    box.appendChild(el("h3", "sub", "The questions, with the key as it will print"));
    paper.items.forEach(function (item, at) {
      var entry = (result.key || [])[at] || {};
      var card = el("article", "qcard ready");
      var top = el("div", "top");
      top.appendChild(el("span", "qid", item.number + " · " + item.questionID));
      top.appendChild(chip(entry.broken ? "key could not be derived" : "key: " + entry.answer, entry.broken ? "bad" : "ok"));
      card.appendChild(top);
      card.appendChild(el("p", "stem", item.stem));
      if (item.options && item.options.length) {
        var list = el("ol", "opts");
        item.options.forEach(function (option) {
          var right = (item.correctOptionIDs || []).indexOf(option.optionID) >= 0;
          var li = el("li", right ? "right" : null);
          li.appendChild(el("span", "l", option.letter));
          li.appendChild(document.createTextNode(option.text));
          list.appendChild(li);
        });
        card.appendChild(list);
      } else if (item.modelAnswer) {
        card.appendChild(el("p", "model", "Model answer: " + item.modelAnswer));
      }
      var meta = el("div", "meta");
      meta.appendChild(chip(item.topic, "tool"));
      meta.appendChild(chip(labelOf(state.vocabulary.difficulties, item.difficulty)));
      meta.appendChild(chip(labelOf(state.vocabulary.blooms, item.bloom)));
      meta.appendChild(chip(item.marks + (item.marks === 1 ? " mark" : " marks")));
      card.appendChild(meta);
      box.appendChild(card);
    });

    if (result.saved) {
      var row = el("div", "btnrow");
      row.appendChild(printLink("Print the question paper", "print/paper?id=" + encodeURIComponent(paper.id), "btn primary"));
      row.appendChild(printLink("Print the answer key", "print/key?id=" + encodeURIComponent(paper.id), "btn"));
      row.appendChild(printLink("Answer key as CSV", "api/key.csv?id=" + encodeURIComponent(paper.id), "btn ghost"));
      box.appendChild(row);
    }
  }

  function printLink(text, href, className) {
    var link = el("a", className, text);
    link.href = href;
    link.target = "_blank";
    link.rel = "noopener";
    return link;
  }

  function describeCell(cell) {
    var parts = [cell.topic || "any topic"];
    if (cell.difficulty) parts.push(labelOf(state.vocabulary.difficulties, cell.difficulty).toLowerCase());
    if (cell.bloom) parts.push(labelOf(state.vocabulary.blooms, cell.bloom).toLowerCase());
    return parts.join(" · ");
  }

  byId("g-reseed").addEventListener("click", function () {
    byId("g-seed").value = String(Math.floor(Math.random() * 1000000000));
    flash("New seed. Generate again to see the paper it produces.", "ok");
  });

  byId("g-preview").addEventListener("click", function () {
    api("POST", "api/paper/preview", generateRequest(false))
      .then(function (result) {
        preview = result;
        drawResult(result);
        var save = byId("g-save");
        save.hidden = false;
        var complete = !result.paper.shortfalls || result.paper.shortfalls.length === 0;
        save.disabled = !complete;
        save.className = complete ? "btn primary" : "btn";
        flash(complete
          ? "This paper meets the blueprint. Save it to print it — saving is what puts it in the history."
          : "This paper does not meet the blueprint. Read the lines below before you decide.",
          complete ? "ok" : "bad");
      })
      .catch(function (err) { preview = null; byId("g-save").hidden = true; clear(byId("g-result")); fail(err); });
  });

  byId("g-save").addEventListener("click", function () {
    var accept = byId("g-accept");
    api("POST", "api/paper", generateRequest(accept && accept.checked))
      .then(function (result) {
        preview = result;
        drawResult(result);
        byId("g-save").hidden = true;
        flash("Saved as " + result.paper.id + ". It is now in the history and can be reprinted from its seed.", "ok");
        return refresh(true);
      })
      .catch(fail);
  });

  /* ---------- papers ---------- */

  function drawPapers() {
    var body = byId("papers-table").querySelector("tbody");
    clear(body);
    state.papers.forEach(function (paper) {
      var tr = document.createElement("tr");
      tr.appendChild(el("td", "mono", paper.id + (paper.code ? " · " + paper.code : "")));
      tr.appendChild(el("td", null, paper.title));
      tr.appendChild(el("td", null, paper.batch || "—"));
      tr.appendChild(el("td", null, paper.satOn || paper.createdAt));
      tr.appendChild(el("td", "num", paper.questions));
      tr.appendChild(el("td", "num", paper.marks));
      tr.appendChild(el("td", "mono", paper.seed));

      var stateCell = document.createElement("td");
      if (paper.keyBroken) stateCell.appendChild(chip(paper.keyBroken + " key entry(ies) broken", "bad"));
      else if (!paper.complete) stateCell.appendChild(chip("incomplete, accepted", "warn"));
      else stateCell.appendChild(chip("meets its blueprint", "ok"));
      tr.appendChild(stateCell);

      var acts = document.createElement("td");
      acts.appendChild(printLink("Paper", "print/paper?id=" + encodeURIComponent(paper.id), null));
      acts.appendChild(document.createTextNode(" · "));
      acts.appendChild(printLink("Key", "print/key?id=" + encodeURIComponent(paper.id), null));
      acts.appendChild(document.createTextNode(" · "));
      acts.appendChild(printLink("Key CSV", "api/key.csv?id=" + encodeURIComponent(paper.id), null));
      acts.appendChild(document.createTextNode(" "));
      var verify = el("button", null, "Check it reproduces");
      verify.type = "button";
      verify.addEventListener("click", function () { verifyPaper(paper.id); });
      acts.appendChild(verify);
      tr.appendChild(acts);

      body.appendChild(tr);
    });
    byId("papers-table").hidden = state.papers.length === 0;
    byId("papers-empty").hidden = state.papers.length > 0;
  }

  function verifyPaper(id) {
    api("GET", "api/paper/verify?id=" + encodeURIComponent(id))
      .then(function (report) {
        var box = byId("verify-result");
        clear(box);
        var verdict = el("div", "verdict " + (report.reproduces ? "yes" : "no"));
        verdict.appendChild(el("div", "k", "Paper " + report.paperID));
        verdict.appendChild(el("div", "v", report.reproduces
          ? "Its seed still reproduces it exactly"
          : "Regenerating from its seed no longer produces this paper"));
        verdict.appendChild(el("p", "sub", report.bankChanged
          ? "The bank has changed since: fingerprint " + report.storedFinger + " then, " + report.currentFinger + " now. The stored paper is what the batch sat, and it reprints unchanged."
          : "The bank is unchanged: fingerprint " + report.storedFinger + "."));
        (report.differences || []).forEach(function (line) {
          verdict.appendChild(el("p", "warnline", line));
        });
        box.appendChild(verdict);
        flash("");
      })
      .catch(fail);
  }

  /* ---------- import, export, settings ---------- */

  byId("import-file").addEventListener("change", function () {
    byId("import-run").disabled = !byId("import-file").files.length;
  });

  byId("import-run").addEventListener("click", function () {
    var file = byId("import-file").files[0];
    if (!file) return;
    var reader = new FileReader();
    reader.onerror = function () { fail(new Error("that file could not be read from disk")); };
    reader.onload = function () {
      api("POST", "api/questions.csv", reader.result, true)
        .then(function (result) { drawImportReport(result); return refresh(); })
        .catch(function (err) { clear(byId("import-report")); fail(err); });
    };
    reader.readAsText(file);
  });

  function drawImportReport(result) {
    var box = byId("import-report");
    clear(box);
    var report = result.report;
    var bad = report.errors.length + report.duplicates.length;
    var verdict = el("div", "verdict " + (bad ? "no" : "yes"));
    verdict.appendChild(el("div", "k", "Import"));
    verdict.appendChild(el("div", "v", bad
      ? report.imported + " imported, " + bad + " not imported"
      : report.imported + " question(s) imported"));
    verdict.appendChild(el("p", "sub", report.rows + " row(s) read; the bank now holds " + result.total + " question(s)."));
    box.appendChild(verdict);

    [["errors", "bad", "Rows that could not be read"],
     ["duplicates", "bad", "Rows already saying what the bank or the file already says"],
     ["warnings", "warn", "Rows imported but not yet usable"]].forEach(function (group) {
      var lines = report[group[0]] || [];
      if (!lines.length) return;
      box.appendChild(el("h3", "sub", group[2]));
      var list = el("ul", "warn-list " + group[1]);
      lines.forEach(function (line) { list.appendChild(el("li", null, line)); });
      box.appendChild(list);
    });
    flash(bad ? "Some rows were not imported. Every one of them is named above." : "Import finished.", bad ? "bad" : "ok");
  }

  byId("s-save").addEventListener("click", function () {
    api("PUT", "api/settings", { centre: byId("s-centre").value })
      .then(function (fresh) { state = fresh; flash("Saved.", "ok"); })
      .catch(fail);
  });

  /* ---------- loading ---------- */

  function drawEverything() {
    byId("data-file").textContent = state.dataFile.split("/").pop();
    byId("data-file").title = state.dataFile;
    byId("data-file-full").textContent = state.dataFile;
    byId("s-centre").value = state.centre || "";
    drawStats();
    drawFilters();
    drawGrid();
    drawPapers();
    drawBank();
    drawCells();
  }

  function refresh(stateOnly) {
    return api("GET", "api/state").then(function (fresh) {
      state = fresh;
      if (stateOnly) {
        drawStats();
        drawPapers();
        return null;
      }
      return api("GET", "api/questions").then(function (rows) {
        questions = rows;
        drawEverything();
        return null;
      });
    });
  }

  api("GET", "api/state")
    .then(function (fresh) {
      state = fresh;
      fillSelect(byId("q-type"), state.vocabulary.types.map(function (t) { return [t.value, t.label]; }));
      fillSelect(byId("q-difficulty"), [["", "— pick one —"]].concat(
        state.vocabulary.difficulties.map(function (d) { return [d.value, d.label]; })));
      fillSelect(byId("q-bloom"), [["", "— pick one —"]].concat(
        state.vocabulary.blooms.map(function (b) { return [b.value, b.label]; })));
      byId("g-seed").value = String(state.suggestedSeed);
      byId("g-saton").value = state.today;
      byId("bp-title").value = "";
      cellDraft = [{ topic: "", difficulty: "", bloom: "", count: 5 }];
      clearEditor();
      return api("GET", "api/questions").then(function (rows) {
        questions = rows;
        drawEverything();
      });
    })
    .catch(function (err) {
      flash("The tool could not be reached: " + (err.message || err), "bad");
    });
})();
