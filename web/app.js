const displayPreferences = [
  { name: "workspace-width", defaultValue: "full", alternateValue: "centered" },
  { name: "interface-font", defaultValue: "sans-serif", alternateValue: "serif" },
];

for (const { name, defaultValue, alternateValue } of displayPreferences) {
  const storageKey = `yunxiao-tickets.${name}`;
  const control = document.getElementById(name);
  let value = defaultValue;

  function applyPreference() {
    document.documentElement.setAttribute(`data-${name}`, value);
    if (control) control.value = value;
  }

  function restorePreference() {
    try {
      value = localStorage.getItem(storageKey) === alternateValue ? alternateValue : defaultValue;
    } catch {
      // Keep the current selection in memory when browser storage is unavailable.
    }
    applyPreference();
  }

  restorePreference();
  window.addEventListener("pageshow", restorePreference);
  window.addEventListener("storage", (event) => {
    if (event.key === storageKey || event.key === null) restorePreference();
  });
  if (control) {
    control.addEventListener("change", () => {
      value = control.value === alternateValue ? alternateValue : defaultValue;
      applyPreference();
      try {
        localStorage.setItem(storageKey, value);
      } catch {
        // The selected preference is already applied to the current page.
      }
    });
  }
}

const displaySettings = document.querySelector("[data-display-settings]");
if (displaySettings) displaySettings.hidden = false;

const detailPage = document.querySelector(".mr-detail-page");
if (detailPage) {
  const titlebar = detailPage.querySelector(".mr-titlebar");
  const nav = detailPage.querySelector(".mr-page-nav");
  const versions = document.getElementById("mr-versions");
  const sidebar = detailPage.querySelector(".mr-sidebar");
  const mobileOverview = detailPage.querySelector(".mr-mobile-overview");
  const narrow = matchMedia("(max-width: 46rem)");

  function measureStickyRegions() {
    detailPage.style.setProperty("--mr-title-height", `${titlebar.getBoundingClientRect().height}px`);
    detailPage.style.setProperty("--mr-nav-height", `${nav.getBoundingClientRect().height}px`);
  }

  function placeOverview() {
    if (narrow.matches) mobileOverview.append(nav, versions);
    else sidebar.prepend(nav, versions);
    measureStickyRegions();
    const hash = location.hash;
    if (hash && Array.from(nav.querySelectorAll("a")).some(link => link.hash === hash)) {
      requestAnimationFrame(() => {
        if (location.hash === hash) document.getElementById(hash.slice(1)).scrollIntoView();
      });
    }
  }

  function markCurrentSection() {
    const hash = location.hash || "#main-content";
    for (const link of nav.querySelectorAll("a")) {
      if (link.hash === hash) link.setAttribute("aria-current", "location");
      else link.removeAttribute("aria-current");
    }
  }

  placeOverview();
  markCurrentSection();
  narrow.addEventListener("change", placeOverview);
  window.addEventListener("hashchange", markCurrentSection);
  if (typeof ResizeObserver !== "undefined") {
    const observer = new ResizeObserver(measureStickyRegions);
    observer.observe(titlebar);
    observer.observe(nav);
  }
}

const commentFilter = document.getElementById("mr-comment-status");
if (commentFilter) {
  const discussion = commentFilter.closest("[data-discussion]");
  const comments = discussion.querySelector(".mr-comments");
  const empty = discussion.querySelector("[data-comment-empty]");

  function filterCommentList(list, resolution) {
    let hasMatches = false;
    for (const comment of list.children) {
      const matches = resolution === "all" || comment.dataset.resolution === resolution;
      const content = comment.querySelector(":scope > .mr-comment-content");
      const replies = comment.querySelector(":scope > .mr-comments");
      const hasMatchingReplies = replies ? filterCommentList(replies, resolution) : false;
      content.hidden = !matches;
      comment.hidden = !matches && !hasMatchingReplies;
      if (!comment.hidden) hasMatches = true;
    }
    list.hidden = !hasMatches;
    return hasMatches;
  }

  function filterComments() {
    empty.hidden = filterCommentList(comments, commentFilter.value);
  }

  commentFilter.closest(".mr-comment-filter").hidden = false;
  commentFilter.addEventListener("change", filterComments);
  window.addEventListener("pageshow", filterComments);
  filterComments();
}

for (const button of document.querySelectorAll("[data-toggle-password]")) {
  const input = document.getElementById(button.dataset.togglePassword);
  button.hidden = false;
  button.addEventListener("click", () => {
    const show = input.type === "password";
    input.type = show ? "text" : "password";
    const label = show ? "隐藏" : "显示";
    button.textContent = label;
    button.setAttribute("aria-label", label + button.dataset.passwordName);
  });
}

for (const form of document.querySelectorAll("[data-auto-submit]")) {
  const select = form.querySelector("select");
  select.addEventListener("change", () => form.requestSubmit());
}

function normalizeSearch(text) {
  return text.normalize("NFKC").toLowerCase();
}

function matchesInOrder(text, term) {
  let offset = 0;
  for (const character of term) {
    const index = text.indexOf(character, offset);
    if (index === -1) return false;
    offset = index + character.length;
  }
  return true;
}

function enableSearchableSelect(select) {
  const label = select.labels[0];
  const control = document.createElement("div");
  control.className = "searchable-select";
  const input = document.createElement("input");
  input.id = select.id + "-search";
  input.className = "text-input";
  input.placeholder = select.dataset.searchableSelect;
  input.autocomplete = "off";
  input.autocapitalize = "none";
  input.spellcheck = false;
  input.setAttribute("role", "combobox");
  input.setAttribute("aria-autocomplete", "list");
  input.setAttribute("aria-expanded", "false");

  const popup = document.createElement("div");
  popup.className = "select-popup";
  popup.hidden = true;
  const list = document.createElement("ul");
  list.id = select.id + "-matches";
  list.setAttribute("role", "listbox");
  list.setAttribute("aria-label", label.textContent.trim());
  input.setAttribute("aria-controls", list.id);
  const empty = document.createElement("p");
  empty.setAttribute("role", "status");
  empty.textContent = "没有匹配的选项";
  popup.append(list, empty);
  control.append(input, popup);
  select.after(control);
  select.hidden = true;
  label.htmlFor = input.id;

  let matches = [];
  let active = -1;
  const options = Array.from(select.options).filter(option => !option.disabled).map((option, index) => {
    const item = document.createElement("li");
    item.id = list.id + "-" + index;
    item.textContent = option.textContent;
    item.setAttribute("role", "option");
    item.setAttribute("aria-selected", "false");
    item.addEventListener("click", () => commit(option));
    return { option, item, text: normalizeSearch(option.textContent + " " + (option.dataset.search || "")) };
  });

  function highlight(index) {
    matches[active]?.item.setAttribute("aria-selected", "false");
    active = index;
    const item = matches[active]?.item;
    if (!item) {
      input.removeAttribute("aria-activedescendant");
      return;
    }
    item.setAttribute("aria-selected", "true");
    input.setAttribute("aria-activedescendant", item.id);
    item.scrollIntoView({block: "nearest", container: "nearest"});
  }

  function filter() {
    const terms = normalizeSearch(input.value).trim().split(/\s+/u).filter(Boolean);
    const direct = [];
    const fuzzy = [];
    for (const option of options) {
      if (terms.every(term => option.text.includes(term))) direct.push(option);
      else if (terms.every(term => matchesInOrder(option.text, term))) fuzzy.push(option);
    }
    highlight(-1);
    matches = direct.concat(fuzzy);
    list.replaceChildren(...matches.map(match => match.item));
    list.scrollTop = 0;
    empty.hidden = matches.length > 0;
  }

  function open() {
    if (!popup.hidden) return;
    input.value = "";
    filter();
    popup.hidden = false;
    input.setAttribute("aria-expanded", "true");
    highlight(matches.findIndex(match => match.option.selected));
  }

  function close() {
    highlight(-1);
    popup.hidden = true;
    input.setAttribute("aria-expanded", "false");
    const selected = select.selectedOptions[0];
    input.value = selected && !selected.disabled ? selected.textContent : "";
  }

  function commit(option) {
    const changed = select.value !== option.value;
    select.value = option.value;
    close();
    if (changed) select.dispatchEvent(new Event("change", {bubbles: true}));
  }

  input.addEventListener("focus", open);
  input.addEventListener("click", open);
  input.addEventListener("blur", close);
  list.addEventListener("mousedown", event => event.preventDefault());
  input.addEventListener("input", () => {
    popup.hidden = false;
    input.setAttribute("aria-expanded", "true");
    filter();
  });
  input.addEventListener("keydown", event => {
    if (event.isComposing || event.keyCode === 229) return;
    switch (event.key) {
      case "ArrowDown":
      case "ArrowUp":
        event.preventDefault();
        open();
        if (matches.length) {
          const next = event.key === "ArrowDown" ? active + 1 : (active < 0 ? matches.length - 1 : active - 1);
          highlight(Math.max(0, Math.min(next, matches.length - 1)));
        }
        break;
      case "Enter":
        event.preventDefault();
        if (popup.hidden) open();
        else if (matches.length) commit(matches[Math.max(active, 0)].option);
        break;
      case "Escape":
        if (popup.hidden) return;
        event.preventDefault();
        close();
        break;
    }
  });
  window.addEventListener("pageshow", close);
  close();
}

for (const select of document.querySelectorAll("[data-searchable-select]:enabled")) {
  enableSearchableSelect(select);
}

const scrollableContent = document.querySelectorAll(".prose pre, .prose table, .raw-details pre");
if (scrollableContent.length && typeof ResizeObserver !== "undefined") {
  const resizeObserver = new ResizeObserver(entries => {
    for (const {target} of entries) {
      const hasOverflow = target.scrollWidth > target.clientWidth || target.scrollHeight > target.clientHeight;
      if (hasOverflow) target.tabIndex = 0;
      else target.removeAttribute("tabindex");
    }
  });
  for (const element of scrollableContent) resizeObserver.observe(element);
}

const loadingDelay = 200;
const loadingAnnouncement = document.createElement("div");
loadingAnnouncement.className = "sr-only";
loadingAnnouncement.setAttribute("role", "status");
document.body.append(loadingAnnouncement);
let pendingLoad = null;

function clearLoading() {
  if (!pendingLoad) return;
  clearTimeout(pendingLoad.timer);
  pendingLoad.overlay?.remove();
  pendingLoad.region?.classList.remove("request-loading-region");
  pendingLoad.region?.removeAttribute("aria-busy");
  loadingAnnouncement.textContent = "";
  pendingLoad = null;
}

function startLoading(trigger, writing = false) {
  clearLoading();
  const pending = { writing };
  pendingLoad = pending;
  pending.timer = setTimeout(() => {
    const target = document.getElementById(trigger.dataset.loadingTarget);
    const bounds = target?.getBoundingClientRect();
    const viewport = window.visualViewport;
    const visibleTop = viewport?.offsetTop ?? 0;
    const visibleBottom = visibleTop + (viewport?.height ?? window.innerHeight);
    const targetVisible = bounds && Math.min(bounds.bottom, visibleBottom) - Math.max(bounds.top, visibleTop) >= 44;
    const region = targetVisible ? target : trigger.closest(".filter-panel, .mr-section") || document.getElementById("main-content");
    if (!region) return;

    const overlay = document.createElement("div");
    overlay.className = "request-loading";
    if (region.clientHeight <= 240) overlay.classList.add("request-loading-centered");
    overlay.setAttribute("aria-hidden", "true");
    const status = document.createElement("span");
    status.className = "request-loading-status";
    status.textContent = trigger.dataset.loadingMessage;
    overlay.append(status);
    pending.region = region;
    pending.overlay = overlay;
    region.classList.add("request-loading-region");
    region.setAttribute("aria-busy", "true");
    region.append(overlay);
    loadingAnnouncement.textContent = status.textContent;
  }, loadingDelay);
}

document.addEventListener("submit", (event) => {
  const form = event.target;
  if (event.defaultPrevented || !form.matches("form[data-loading-target]")) return;
  if (pendingLoad?.writing) {
    event.preventDefault();
    return;
  }
  startLoading(form, form.method === "post");
});

document.addEventListener("click", (event) => {
  if (event.defaultPrevented || event.button !== 0 || event.altKey ||
      event.ctrlKey || event.metaKey || event.shiftKey) return;
  const link = event.target.closest("a[data-loading-target]");
  if (!link || link.hasAttribute("download") || (link.target && link.target !== "_self")) return;
  if (pendingLoad?.writing) {
    event.preventDefault();
    return;
  }
  startLoading(link);
});

window.addEventListener("pagehide", clearLoading);
window.addEventListener("pageshow", (event) => {
  if (event.persisted) clearLoading();
});
window.navigation?.addEventListener("navigate", (event) => {
  const pending = pendingLoad;
  if (!pending || event.destination.sameDocument) return;
  event.signal.addEventListener("abort", () => {
    if (pendingLoad === pending) clearLoading();
  }, {once: true});
});

const searchForm = document.querySelector("[data-search-form]");
if (searchForm) {
  const submit = searchForm.querySelector("button[type=submit]");
  const numberInput = searchForm.querySelector("#number");

  document.addEventListener("keydown", (event) => {
    if ((event.key !== "/" && event.code !== "Slash") || !event.altKey ||
        event.defaultPrevented || event.isComposing || event.ctrlKey || event.metaKey || numberInput.disabled ||
        submit.disabled || pendingLoad) {
      return;
    }
    const target = event.target;
    if (target !== numberInput && target instanceof HTMLElement &&
        (target.isContentEditable || target.closest("input, textarea, select, [role=textbox]"))) {
      return;
    }
    event.preventDefault();
    numberInput.focus();
    numberInput.select();
  });
}

const copyButton = document.querySelector("[data-copy-number]");
if (copyButton) {
  copyButton.hidden = !navigator.clipboard;
  copyButton.addEventListener("click", async () => {
    const label = copyButton.querySelector("span");
    label.setAttribute("aria-live", "polite");
    try {
      await navigator.clipboard.writeText(copyButton.dataset.copyNumber);
      label.textContent = "已复制";
    } catch {
      label.textContent = "复制失败";
    }
  });
}
