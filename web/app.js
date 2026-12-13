"use strict";

let examples = {};
let defaultExample = "hello";

const targetNames = {
  arm64_apple: "macOS ARM64",
  arm64: "Linux ARM64",
  amd64: "Linux AMD64",
};

const storageKey = "qbe-go-playground-v1";

const el = {
  source: document.getElementById("source"),
  gutter: document.getElementById("gutter"),
  output: document.getElementById("output"),
  assembly: document.getElementById("assembly"),
  target: document.getElementById("target"),
  optimize: document.getElementById("optimize"),
  debug: document.getElementById("debug"),
  example: document.getElementById("example"),
  compile: document.getElementById("compile"),
  copy: document.getElementById("copy"),
  download: document.getElementById("download"),
  status: document.getElementById("status"),
  statusText: document.getElementById("status-text"),
  error: document.getElementById("error"),
  errorText: document.getElementById("error-text"),
  errorClose: document.getElementById("error-close"),
  version: document.getElementById("version"),
};

let ready = false;
let lastOutput = "";

function init() {
  examples = loadExamples();
  defaultExample = Object.hasOwn(examples, "hello")
    ? "hello"
    : Object.keys(examples)[0] || "custom";
  restoreState();
  bindUI();
  updateGutter();
  setStatus("Loading compiler…", "busy");
  if (Object.keys(examples).length === 0) {
    showError("No playground examples were generated. Run: go run ./cmd/qbe-dev playground -serve");
  }
  boot();
}

function loadExamples() {
  const list = Array.isArray(window.QBE_EXAMPLES) ? window.QBE_EXAMPLES : [];
  const map = {};
  el.example.innerHTML = "";

  for (const item of list) {
    if (!item || typeof item.name !== "string" || typeof item.source !== "string") continue;
    map[item.name] = item.source;
    const option = document.createElement("option");
    option.value = item.name;
    option.textContent = item.name;
    el.example.appendChild(option);
  }

  const custom = document.createElement("option");
  custom.value = "custom";
  custom.textContent = "custom";
  el.example.appendChild(custom);
  return map;
}

function restoreState() {
  let state = null;
  try {
    state = JSON.parse(localStorage.getItem(storageKey) || "null");
  } catch {
    state = null;
  }

  if (state && typeof state.source === "string" && state.source.length > 0) {
    el.source.value = state.source;
  } else {
    el.source.value = examples[defaultExample] || "";
  }

  let selected = defaultExample;
  if (state) {
    if (Object.hasOwn(targetNames, state.target)) el.target.value = state.target;
    if (state.optimize === "0" || state.optimize === "1") el.optimize.value = state.optimize;
    el.debug.checked = Boolean(state.debug);
    if (state.example === "custom" || Object.hasOwn(examples, state.example)) {
      selected = state.example;
    }
  }
  el.example.value = selected;

  if (selected !== "custom") {
    const sample = examples[selected];
    if (sample !== undefined && sample !== el.source.value) el.example.value = "custom";
  }
}

function saveState() {
  try {
    localStorage.setItem(storageKey, JSON.stringify({
      source: el.source.value,
      target: el.target.value,
      optimize: el.optimize.value,
      debug: el.debug.checked,
      example: el.example.value,
    }));
  } catch {
    // Local storage is optional; private browsing can disable it.
  }
}

function bindUI() {
  el.source.addEventListener("input", () => {
    const sample = examples[el.example.value];
    if (el.example.value !== "custom" && sample !== el.source.value) {
      el.example.value = "custom";
    }
    updateGutter();
    saveState();
  });
  el.source.addEventListener("scroll", () => {
    el.gutter.scrollTop = el.source.scrollTop;
  });
  el.source.addEventListener("keydown", (event) => {
    if (event.key === "Tab") {
      event.preventDefault();
      const start = el.source.selectionStart;
      const end = el.source.selectionEnd;
      el.source.setRangeText("\t", start, end, "end");
      updateGutter();
      saveState();
    }
  });

  el.example.addEventListener("change", () => {
    const sample = examples[el.example.value];
    if (sample === undefined) return;
    el.source.value = sample;
    updateGutter();
    saveState();
    compile();
  });

  for (const control of [el.target, el.optimize, el.debug]) {
    control.addEventListener("change", () => {
      saveState();
      compile();
    });
  }

  el.compile.addEventListener("click", compile);
  el.copy.addEventListener("click", copyOutput);
  el.download.addEventListener("click", downloadOutput);
  el.errorClose.addEventListener("click", clearError);

  document.addEventListener("keydown", (event) => {
    if ((event.metaKey || event.ctrlKey) && event.key === "Enter") {
      event.preventDefault();
      compile();
    }
  });
}

function updateGutter() {
  const lines = el.source.value.split("\n").length;
  let text = "";
  for (let i = 1; i <= lines; i++) text += i + "\n";
  el.gutter.textContent = text;
  el.gutter.scrollTop = el.source.scrollTop;
}

async function boot() {
  if (typeof Go === "undefined") {
    fail("wasm_exec.js did not load.");
    return;
  }
  if (typeof WebAssembly === "undefined") {
    fail("This browser does not support WebAssembly.");
    return;
  }

  try {
    const go = new Go();
    const instance = await instantiate(go);
    const running = go.run(instance);
    if (running && typeof running.catch === "function") {
      running.catch((error) => {
        ready = false;
        el.compile.disabled = true;
        setStatus("Compiler stopped", "error");
        showError(String(error));
      });
    }

    await waitFor(
      () => window.qbeReady === true && typeof window.qbeCompile === "function",
      15000,
    );

    ready = true;
    el.compile.disabled = false;
    el.version.textContent = `QBE-Go ${window.qbeVersion || "dev"}`;
    setStatus("Ready · edit the IR, then press Compile", "ok");
    compile();
  } catch (error) {
    fail(error);
  }
}

async function instantiate(go) {
  const url = "qbe-playground.wasm";
  if (WebAssembly.instantiateStreaming) {
    try {
      const response = await fetch(url);
      if (!response.ok) throw new Error(`${response.status} ${response.statusText}`);
      const result = await WebAssembly.instantiateStreaming(response, go.importObject);
      return result.instance;
    } catch {
      // Some static servers do not send application/wasm. Retry as bytes.
    }
  }

  let response;
  try {
    response = await fetch(url);
  } catch (error) {
    throw new Error(
      `could not fetch ${url} (${error.message}). ` +
      "Serve the playground over HTTP; opening index.html from disk does not work.",
    );
  }
  if (!response.ok) {
    throw new Error(`could not fetch ${url}: ${response.status} ${response.statusText}`);
  }
  const bytes = await response.arrayBuffer();
  const result = await WebAssembly.instantiate(bytes, go.importObject);
  return result.instance;
}

function waitFor(predicate, timeoutMs) {
  return new Promise((resolve, reject) => {
    const start = performance.now();
    function tick() {
      if (predicate()) {
        resolve();
        return;
      }
      if (performance.now() - start > timeoutMs) {
        reject(new Error("timed out waiting for the compiler to start"));
        return;
      }
      setTimeout(tick, 25);
    }
    tick();
  });
}

function compile() {
  if (!ready) return;

  clearError();
  setStatus("Compiling…", "busy");
  el.compile.disabled = true;

  const source = el.source.value;
  const target = el.target.value;
  const optimize = el.optimize.value === "1";
  const debug = el.debug.checked;

  // Let the status paint before the Go call blocks the main thread.
  requestAnimationFrame(() => {
    setTimeout(() => {
      try {
        const result = window.qbeCompile(source, target, optimize, debug);
        if (!result || !result.ok) {
          const message = result && result.error ? result.error : "compilation failed";
          clearOutput();
          showError(message);
          setStatus("Compile failed", "error");
          return;
        }

        lastOutput = String(result.output || "");
        el.assembly.textContent = lastOutput;
        el.output.scrollTop = 0;
        el.copy.disabled = lastOutput.length === 0;
        el.download.disabled = lastOutput.length === 0;

        const milliseconds = Number(result.milliseconds) || 0;
        const bytes = Number(result.bytes) || lastOutput.length;
        setStatus(
          `Compiled in ${milliseconds.toFixed(1)} ms · ${formatBytes(bytes)} · ${targetNames[target] || target}`,
          "ok",
        );
      } catch (error) {
        clearOutput();
        showError(error && error.message ? error.message : String(error));
        setStatus("Compile failed", "error");
      } finally {
        el.compile.disabled = !ready;
      }
    }, 0);
  });
}

function clearOutput() {
  lastOutput = "";
  el.assembly.textContent = "";
  el.copy.disabled = true;
  el.download.disabled = true;
}

function setStatus(text, state) {
  el.statusText.textContent = text;
  el.status.dataset.state = state || "";
}

function showError(message) {
  el.errorText.textContent = message;
  el.error.classList.remove("hidden");
}

function clearError() {
  el.error.classList.add("hidden");
  el.errorText.textContent = "";
}

function fail(error) {
  ready = false;
  el.compile.disabled = true;
  const message = error && error.message ? error.message : String(error);
  showError(`Could not start the compiler: ${message}`);
  setStatus("Compiler failed to load", "error");
}

async function copyOutput() {
  if (!lastOutput) return;
  try {
    await navigator.clipboard.writeText(lastOutput);
    flash(el.copy, "Copied");
  } catch {
    const helper = document.createElement("textarea");
    helper.value = lastOutput;
    helper.setAttribute("readonly", "");
    helper.style.position = "fixed";
    helper.style.opacity = "0";
    document.body.appendChild(helper);
    helper.select();
    document.execCommand("copy");
    helper.remove();
    flash(el.copy, "Copied");
  }
}

function downloadOutput() {
  if (!lastOutput) return;
  const blob = new Blob([lastOutput], { type: "text/plain;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = `qbe-${el.target.value}.s`;
  document.body.appendChild(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function flash(button, text) {
  const previous = button.textContent;
  button.textContent = text;
  setTimeout(() => {
    button.textContent = previous;
  }, 1200);
}

function formatBytes(bytes) {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KiB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MiB`;
}

init();
