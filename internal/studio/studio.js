"use strict";

const language = {
  ja: {
    skip:"作業領域へ移動", uiLanguage:"表示言語", connection:"ローカル接続", token:"アクセストークン", connect:"接続", source:"原稿と資源", drop:"原稿をドロップ", choose:"またはファイルを選択", assets:"画像資源", gaijiMap:"外字マップ（TSV）", assetsHelp:"画像ごとに原稿内の参照名を設定できます。", settings:"変換設定", input:"入力形式", encoding:"文字コード", output:"出力形式", writing:"書字方向", default:"既定", horizontal:"横書き", vertical:"縦書き", entry:"ZIP 内の原稿", entryFormat:"ZIP 内の形式", gaiji:"外字方針", resolve:"解決する", preserve:"原文を保持", strict:"警告をエラーとして扱う", metadata:"書誌情報", title:"書名", authors:"著者（1行に1名）", bookLanguage:"原稿の言語", identifier:"識別子", modified:"更新日時（UTC）", capabilities:"対応機能", feature:"機能", validate:"検証", inspect:"IR 検査", convert:"変換を開始", reports:"ジョブと診断", empty:"原稿を選択して検証または変換してください。", preview:"HTML プレビュー", previewHelp:"組版確認用です。電子書籍リーダーの表示とは異なる場合があります。", disconnected:"接続するには起動時のトークンを入力してください。", connected:"ローカルサーバーに接続しました。", offline:"サーバーに接続できません。起動状態を確認してください。", auth:"トークンを確認してください。", uploading:"アップロード中", queued:"待機中", staging:"入力を保管中", running:"変換中", completed:"完了", succeeded:"完了", failed:"失敗", canceled:"キャンセル済み", cancelled:"キャンセル済み", cancel:"キャンセル", waiting:"待機中", pending:"待機中", cancelling:"キャンセルを要求しました", download:"ダウンロード", remove:"選択を解除", more:"次の診断", result:"検査結果", duplicateAsset:"画像参照名が空または重複しています。", matchFailed:"成果物の SHA-256 が一致しません。", previewLimit:"8 MiB を超える文書はダウンロードしてください。", selectionLimit:"一度に選択できる原稿は32件までです。", none:"対象外", full:"対応", conditional:"条件付き", fallback:"代替", loss:"欠落", unsupported:"対象外"
  },
  en: {
    skip:"Skip to workspace", uiLanguage:"Interface language", connection:"Local connection", token:"Access token", connect:"Connect", source:"Manuscripts and resources", drop:"Drop manuscripts here", choose:"or choose files", assets:"Image resources", gaijiMap:"Gaiji map (TSV)", assetsHelp:"Set each image’s name as referenced in the manuscript.", settings:"Conversion settings", input:"Input format", encoding:"Encoding", output:"Output format", writing:"Writing mode", default:"Default", horizontal:"Horizontal", vertical:"Vertical", entry:"Manuscript in ZIP", entryFormat:"Format in ZIP", gaiji:"Gaiji policy", resolve:"Resolve", preserve:"Preserve source", strict:"Treat warnings as errors", metadata:"Bibliographic metadata", title:"Title", authors:"Authors (one per line)", bookLanguage:"Manuscript language", identifier:"Identifier", modified:"Modified time (UTC)", capabilities:"Format capabilities", feature:"Feature", validate:"Validate", inspect:"Inspect IR", convert:"Start conversion", reports:"Jobs and diagnostics", empty:"Select a manuscript to validate or convert.", preview:"HTML preview", previewHelp:"For checking layout. Ebook readers may render the book differently.", disconnected:"Enter the token from server startup to connect.", connected:"Connected to the local server.", offline:"Cannot connect. Check that the server is running.", auth:"Check the access token.", uploading:"Uploading", queued:"Queued", staging:"Staging input", running:"Running", completed:"Completed", succeeded:"Completed", failed:"Failed", canceled:"Canceled", cancelled:"Canceled", cancel:"Cancel", waiting:"Queued", pending:"Queued", cancelling:"Cancellation requested", download:"Download", remove:"Remove", more:"More diagnostics", result:"Inspection result", duplicateAsset:"Image reference names must be unique and nonempty.", matchFailed:"The artifact SHA-256 did not match.", previewLimit:"Download documents larger than 8 MiB.", selectionLimit:"Select up to 32 manuscripts at a time.", none:"Not applicable", full:"Supported", conditional:"Conditional", fallback:"Fallback", loss:"Lost", unsupported:"Unsupported"
  }
};
const byID = id => document.getElementById(id);
const words = key => language[byID("ui-language").value][key] ?? key;
const label = (node, key) => {
  node.dataset.label = key;
  node.textContent = words(key);
};
function element(name, text, className) {
  const node = document.createElement(name);
  if (text !== undefined) node.textContent = text;
  if (className) node.className = className;
  return node;
}

let token = "";
let profiles = null;
let selected = [];
let initiating = false;
let connectionMessage = "disconnected";

function syncActions() {
  for (const id of ["validate", "inspect", "convert"]) {
    byID(id).disabled = !profiles || !selected.length || initiating;
  }
  label(byID("connection-status"), connectionMessage);
}
byID("ui-language").onchange = () => {
  document.documentElement.lang = byID("ui-language").value;
  for (const node of document.querySelectorAll("[data-label]")) node.textContent = words(node.dataset.label);
  byID("preview").title = words("preview");
  showMatrix();
};

async function request(path, options = {}) {
  const headers = new Headers(options.headers);
  headers.set("Authorization", "Bearer " + token);
  let response;
  try {
    response = await fetch(path, {...options, headers, cache: "no-store", credentials: "omit",
      redirect: "error", signal: AbortSignal.timeout(60000)});
  } catch {
    throw Error("offline");
  }
  if (response.status === 401) {
    token = "";
    profiles = null;
    connectionMessage = "auth";
    syncActions();
    throw Error("auth");
  }
  return response;
}
async function json(path, options = {}) {
  const response = await request(path, options);
  const body = await response.json().catch(() => ({}));
  if (!response.ok) {
    const error = Error(body.error?.code ?? body.error_code ?? body.code ?? String(response.status));
    error.data = body;
    throw error;
  }
  return body;
}

function fill(select, values, initial, defaultValue) {
  const previous = select.value || initial;
  const choices = values.map(value => new Option(value, value));
  if (defaultValue) {
    const option = new Option(words(defaultValue), "");
    option.dataset.label = defaultValue;
    choices.unshift(option);
  }
  select.replaceChildren(...choices);
  if (choices.some(option => option.value === previous)) select.value = previous;
}

byID("connect-form").onsubmit = async event => {
  event.preventDefault();
  if (initiating) return;
  const candidate = byID("token").value.trim();
  byID("token").value = "";
  token = candidate;
  byID("connect").disabled = true;
  try {
    profiles = await json("/v1/formats");
    fill(byID("from"), profiles.readers.map(p => p.id), "aozora");
    fill(byID("entry-format"), profiles.readers.filter(p => !["zip", "cbz"].includes(p.id)).map(p => p.id), "aozora");
    fill(byID("to"), profiles.writers.map(p => p.id), "epub");
    updateOptions();
    connectionMessage = "connected";
  } catch (error) {
    connectionMessage = error.message === "auth" ? "auth" : "offline";
    profiles = null;
    token = "";
  } finally {
    byID("connect").disabled = false;
    syncActions();
  }
};

function showMatrix() {
  if (!profiles) return;
  const input = profiles.readers.find(p => p.id === byID("from").value)?.features ?? {};
  const output = profiles.writers.find(p => p.id === byID("to").value)?.features ?? {};
  const rows = Object.keys({...input, ...output}).sort().map(feature => {
    const row = element("tr");
    const heading = element("th", feature);
    heading.scope = "row";
    row.append(heading, element("td", words(input[feature] ?? "none")), element("td", words(output[feature] ?? "none")));
    return row;
  });
  byID("capabilities").replaceChildren(...rows);
}
function updateOptions() {
  const format = byID("from").value;
  const archive = format === "zip";
  byID("entry-label").hidden = !archive;
  byID("entry-format-label").hidden = !archive;
  const encodingProfile = profiles.readers.find(p => p.id === (archive ? byID("entry-format").value : format));
  fill(byID("encoding"), encodingProfile?.encodings ?? [], "utf-8", archive ? undefined : "default");
  byID("encoding").disabled = !encodingProfile?.encodings.length;
  byID("assets").disabled = ["zip", "cbz"].includes(format);
  for (const input of byID("asset-names").querySelectorAll("input")) input.disabled = byID("assets").disabled;
  showMatrix();
}
for (const id of ["from", "to", "entry-format"]) byID(id).onchange = updateOptions;

function addFiles(files) {
  if (selected.length + files.length > 32) {
    byID("activity").textContent = words("selectionLimit");
    return;
  }
  selected = [...selected, ...Array.from(files)];
  showFiles();
}
function showFiles() {
  byID("files").replaceChildren(...selected.map((file, index) => {
    const item = element("li", file.name + " ");
    const remove = element("button", undefined, "secondary");
    label(remove, "remove");
    remove.onclick = () => {
      selected.splice(index, 1);
      showFiles();
    };
    item.append(remove);
    return item;
  }));
  syncActions();
}
byID("manuscripts").onchange = event => {
  addFiles(event.target.files);
  event.target.value = "";
};
const drop = byID("drop-zone");
drop.ondragover = event => { event.preventDefault(); drop.classList.add("drag"); };
drop.ondragleave = () => drop.classList.remove("drag");
drop.ondrop = event => {
  event.preventDefault();
  drop.classList.remove("drag");
  addFiles(event.dataTransfer.files);
};
byID("assets").onchange = event => {
  byID("asset-names").replaceChildren(...Array.from(event.target.files, file => {
    const row = element("label", file.name);
    const name = element("input");
    name.value = file.name;
    row.append(name);
    return row;
  }));
};

function settings() {
  const values = {
    from: byID("from").value, to: byID("to").value, encoding: byID("encoding").value,
    writing_mode: byID("writing").value, gaiji_policy: byID("gaiji-policy").value, strict: byID("strict").checked,
    title: byID("book-title").value, language: byID("book-language").value,
    identifier: byID("identifier").value, modified: byID("modified").value
  };
  const authors = byID("authors").value.split("\n").map(author => author.trim()).filter(Boolean);
  if (authors.length) values.authors = authors;
  if (values.from === "zip") {
    values.entry = byID("entry").value;
    values.entry_format = byID("entry-format").value;
  }
  return values;
}
function resources() {
  const assets = byID("assets").disabled ? [] : Array.from(byID("assets").files);
  const names = assets.length ? Array.from(byID("asset-names").querySelectorAll("input"), node => node.value) : [];
  if (names.some(name => !name) || new Set(names).size !== names.length) throw Error("duplicateAsset");
  return {gaiji: byID("gaiji-map").files[0], assets: assets.map((file, index) => [names[index], file])};
}
function upload(file, values, files) {
  const form = new FormData();
  form.set("options", JSON.stringify(values));
  form.set("manuscript", file, "manuscript");
  if (files.gaiji) form.set("gaiji_map", files.gaiji, "gaiji-map");
  for (const [name, asset] of files.assets) form.set("asset:" + name, asset, "image");
  return {method:"POST", body:form};
}

function makeReport(file) {
  const report = element("article", undefined, "report");
  const header = element("header");
  const status = element("span", undefined, "status");
  status.setAttribute("role", "status");
  label(status, "uploading");
  const actions = element("div", undefined, "report-actions");
  const diagnostics = element("ul");
  diagnostics.hidden = true;
  header.append(element("h3", file.name), status);
  report.append(header, actions, diagnostics);
  byID("empty").hidden = true;
  byID("reports").prepend(report);
  return {report, status, actions, diagnostics};
}
function addDiagnostics(ui, diagnostics = []) {
  for (const item of diagnostics ?? []) {
    const span = item.span ? " [" + item.span.start + ", " + item.span.end + ")" : "";
    ui.diagnostics.append(element("li", [item.severity, item.code, item.source ?? "", item.message].filter(Boolean).join(" · ") + span));
  }
  ui.diagnostics.hidden = !ui.diagnostics.children.length;
}
function button(parent, key, handler) {
  const control = element("button", undefined, "secondary");
  label(control, key);
  control.onclick = async () => {
    control.disabled = true;
    try {
      await handler();
    } catch (error) {
      byID("activity").textContent = words(error.message);
    } finally {
      control.disabled = false;
    }
  };
  parent.append(control);
  return control;
}
function showError(ui, error) {
  ui.status.classList.add("error");
  label(ui.status, "failed");
  ui.report.append(element("p", words(error.message), "error"));
  addDiagnostics(ui, error.data?.diagnostics);
  if (error.message === "offline") {
    connectionMessage = "offline";
    syncActions();
  }
}
const pending = new Set(["queued", "staging", "running", "waiting", "pending"]);
const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));

async function poll(job, ui, filename) {
  const path = "/v1/jobs/" + encodeURIComponent(job.id);
  ui.report.dataset.job = job.id;
  const cancel = button(ui.actions, "cancel", async () => {
    await json(path + "/cancel", {method:"POST"});
    label(ui.status, "cancelling");
  });
  try {
    while (pending.has(job.state)) {
      label(ui.status, job.state);
      await sleep(300);
      job = await json(path);
    }
    label(ui.status, job.state);
    if (job.error_code) ui.report.append(element("p", job.error_code, "error"));
    async function loadDiagnostics(offset) {
      const page = await json(path + "/diagnostics?offset=" + offset + "&limit=50");
      addDiagnostics(ui, page.diagnostics);
      const loaded = page.diagnostics?.length ?? 0;
      return loaded === 50 && offset + loaded < page.total;
    }
    if (await loadDiagnostics(0)) {
      let offset = 50;
      const more = button(ui.actions, "more", async () => {
        if (!await loadDiagnostics(offset)) more.remove();
        offset += 50;
      });
    }
    const artifact = job.artifact;
    if (artifact) {
      button(ui.actions, "download", async () => {
        const blob = await artifactBlob(artifact);
        const href = URL.createObjectURL(blob);
        const link = element("a");
        link.href = href;
        link.download = filename.replace(/\.[^.]*$/, "") + "." + ({markdown:"md"}[artifact.format] ?? artifact.format);
        link.click();
        setTimeout(() => URL.revokeObjectURL(href), 30000);
      });
      if (artifact.format === "html") button(ui.actions, "preview", async () => {
        if (artifact.size > (8 << 20)) throw Error("previewLimit");
        const body = await (await artifactBlob(artifact)).text();
        byID("preview").srcdoc = previewDocument(body);
        byID("preview-section").hidden = false;
        byID("preview").focus();
      });
    }
  } catch (error) {
    showError(ui, error);
  } finally {
    cancel.remove();
  }
}
async function artifactBlob(artifact) {
  const response = await request("/v1/artifacts/" + encodeURIComponent(artifact.id));
  if (!response.ok) throw Error(String(response.status));
  const bytes = await response.arrayBuffer();
  const checksum = await crypto.subtle.digest("SHA-256", bytes);
  const hex = Array.from(new Uint8Array(checksum), byte => byte.toString(16).padStart(2, "0")).join("");
  if (artifact.size !== bytes.byteLength || artifact.sha256 !== hex) throw Error("matchFailed");
  return new Blob([bytes], {type:"application/octet-stream"});
}

const previewTags = new Set(("main nav section p div span h1 h2 h3 h4 h5 h6 ol ul li em strong ruby rt rp br hr blockquote pre code figure figcaption img").split(" "));
function previewDocument(markup) {
  // Parse in an inert template, then rebuild an allowlisted document without URL-bearing links.
  const template = element("template");
  template.innerHTML = markup;
  const output = document.implementation.createHTMLDocument();
  const mode = /^<!doctype html>\s*<html\b[^>]*\bclass="(vertical-rl|horizontal-tb)"[^>]*>/i.exec(markup)?.[1];
  if (mode) output.documentElement.className = mode;
  const csp = output.createElement("meta");
  csp.httpEquiv = "Content-Security-Policy";
  csp.content = "default-src 'none'; img-src data:; style-src 'unsafe-inline'; form-action 'none'; base-uri 'none'";
  output.head.prepend(csp);
  const style = output.createElement("style");
  style.textContent = publicationCSS + "body{padding:1rem;line-height:1.7}main{max-block-size:70vh}img{max-inline-size:100%}";
  output.head.append(style);
  let budget = 60000;
  function copy(source, parent, depth) {
    if (--budget < 0 || depth > 128) throw Error("previewLimit");
    if (source.nodeType === Node.TEXT_NODE) {
      parent.append(output.createTextNode(source.data));
      return;
    }
    const tag = source.localName === "a" ? "span" : source.localName;
    if (!previewTags.has(tag) || source.namespaceURI !== "http://www.w3.org/1999/xhtml") return;
    const target = output.createElement(tag);
    const classes = source.getAttribute("class");
    if (classes && /^[a-z0-9 _-]{1,160}$/.test(classes)) target.className = classes;
    const inline = source.getAttribute("style");
    if (inline && /^(?:(?:margin-inline-(?:start|end):\d{1,3}em|text-align:end);){1,3}$/.test(inline)) {
      target.setAttribute("style", inline);
    }
    if (tag === "img") {
      const src = source.getAttribute("src");
      if (!src || !/^data:image\/(?:png|jpeg);base64,[A-Za-z0-9+/=]+$/.test(src)) return;
      target.src = src;
      target.alt = source.getAttribute("alt") ?? "";
    }
    for (const attr of (tag === "img" ? ["width", "height"] : tag === "ol" ? ["start"] : [])) {
      const value = source.getAttribute(attr);
      if (value && /^\d{1,5}$/.test(value)) target.setAttribute(attr, value);
    }
    parent.append(target);
    for (const child of source.childNodes) copy(child, target, depth + 1);
  }
  for (const node of template.content.childNodes) copy(node, output.body, 0);
  return "<!doctype html>" + output.documentElement.outerHTML;
}

async function operate(operation) {
  if (initiating || !selected.length || !profiles) return;
  initiating = true;
  byID("activity").textContent = "";
  syncActions();
  const work = [];
  try {
    const values = settings();
    const files = resources();
    for (const file of selected.slice()) {
      const ui = makeReport(file);
      try {
        const path = operation === "convert" ? "/v1/jobs" : "/v1/" + operation;
        const result = await json(path, upload(file, values, files));
        if (operation === "convert") {
          work.push(poll(result, ui, file.name));
        } else {
          label(ui.status, result.error_code ? "failed" : "completed");
          addDiagnostics(ui, result.diagnostics);
          if (result.error_code) ui.report.append(element("p", result.error_code, "error"));
          if (result.document !== undefined) {
            const details = element("details");
            const summary = element("summary");
            label(summary, "result");
            details.append(summary, element("pre", JSON.stringify(result.document, null, 2)));
            ui.report.append(details);
          }
        }
      } catch (error) {
        showError(ui, error);
      }
    }
  } catch (error) {
    byID("activity").textContent = words(error.message);
  } finally {
    await Promise.allSettled(work);
    initiating = false;
    syncActions();
  }
}
for (const operation of ["validate", "inspect", "convert"]) byID(operation).onclick = () => operate(operation);
syncActions();
