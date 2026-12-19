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
  const narrow = matchMedia("(max-width: 46rem), (max-width: 64rem) and (hover: none) and (pointer: coarse)");
  const touch = matchMedia("(hover: none) and (pointer: coarse)");
  const viewport = document.querySelector('meta[name="viewport"]');
  const defaultViewport = viewport.content;
  const menu = detailPage.querySelector(".mr-mobile-menu");
  const titleDialog = detailPage.querySelector(".mr-title-dialog");

  function measureStickyRegions() {
    detailPage.style.setProperty("--mr-title-height", `${titlebar.getBoundingClientRect().height}px`);
    detailPage.style.setProperty("--mr-nav-height", `${nav.getBoundingClientRect().height}px`);
  }

  function placeOverview() {
    const mobile = narrow.matches;
    detailPage.toggleAttribute("data-mobile-detail", mobile);
    viewport.content = mobile && touch.matches ? defaultViewport + ", maximum-scale=1, user-scalable=no" : defaultViewport;
    menu.open = false;
    if (mobile) {
      titlebar.append(nav);
      mobileOverview.append(versions);
    } else {
      sidebar.prepend(nav, versions);
      if (titleDialog.open) titleDialog.close();
    }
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
  touch.addEventListener("change", placeOverview);
  detailPage.querySelector(".mr-mobile-title").addEventListener("click", () => titleDialog.showModal());
  document.addEventListener("click", event => {
    if (menu.open && !menu.contains(event.target)) menu.open = false;
  });
  menu.addEventListener("keydown", event => {
    if (event.key === "Escape" && menu.open) {
      menu.open = false;
      menu.querySelector("summary").focus();
    }
  });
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
  const folds = Array.from(comments.querySelectorAll(".mr-comment-replies"));
  const foldActions = discussion.querySelector(".mr-fold-actions");
  const announcement = discussion.querySelector("[data-comment-announcement]");
  const unresolvedCount = detailPage.querySelector("[data-mr-unresolved-count]");
  const stateLabels = { resolved: "已解决", unresolved: "未解决", unknown: "状态未知" };
  let unfilteredFolds = null;

  function filterCommentList(list, inherited, revealMatches) {
    let count = 0;
    for (const comment of list.children) {
      const resolution = comment.hasAttribute("data-explicit-resolution") ? comment.dataset.resolution : inherited;
      if (comment.dataset.resolution !== resolution) comment.dataset.resolution = resolution;
      const matches = commentFilter.value === "all" || commentFilter.value === resolution;
      const content = comment.querySelector(":scope > .mr-comment-content");
      const context = comment.querySelector(":scope > .mr-comment-context");
      const state = content.querySelector(".status-badge");
      if (state.dataset.status !== resolution) {
        state.dataset.status = resolution;
        state.textContent = stateLabels[resolution];
      }
      const form = content.querySelector(".mr-comment-resolution");
      if (form && !form.hasAttribute("aria-busy")) {
        const resolved = resolution === "resolved";
        form.elements.resolved.value = String(!resolved);
        form.querySelector("button").textContent = resolved ? "取消已解决" : "标记为已解决";
      }
      const replies = comment.querySelector(":scope > .mr-comment-replies");
      let matchesBelow = 0;
      if (replies) {
        matchesBelow = filterCommentList(replies.querySelector(":scope > .mr-comments"), resolution, revealMatches);
        replies.hidden = matchesBelow === 0;
        replies.querySelector(":scope > summary [data-reply-count]").textContent = matchesBelow;
        if (revealMatches && matchesBelow) replies.open = true;
      }
      content.hidden = !matches;
      context.hidden = matches || matchesBelow === 0;
      comment.hidden = !matches && matchesBelow === 0;
      count += Number(matches) + matchesBelow;
    }
    return count;
  }

  function filterComments(revealMatches = false) {
    const matches = filterCommentList(comments, "unknown", revealMatches);
    comments.hidden = !matches;
    empty.hidden = matches > 0;
    foldActions.hidden = !folds.some(fold => !fold.hidden);
  }

  function changeFilter() {
    if (commentFilter.value === "all") {
      if (unfilteredFolds) folds.forEach((fold, index) => { fold.open = unfilteredFolds[index]; });
      unfilteredFolds = null;
      filterComments();
    } else {
      unfilteredFolds ??= folds.map(fold => fold.open);
      filterComments(true);
    }
  }

  foldActions.addEventListener("click", event => {
    const button = event.target.closest("[data-fold-all]");
    if (!button) return;
    for (const fold of folds) {
      if (!fold.hidden) fold.open = button.dataset.foldAll === "open";
    }
  });

  discussion.addEventListener("submit", async event => {
    const form = event.target;
    if (!form.matches(".mr-comment-resolution")) return;
    event.preventDefault();
    if (form.hasAttribute("aria-busy")) return;
    const button = form.querySelector("button");
    const error = form.querySelector(".mr-comment-error");
    const resolved = form.elements.resolved.value === "true";
    const body = new URLSearchParams(new FormData(form));
    form.setAttribute("aria-busy", "true");
    button.setAttribute("aria-disabled", "true");
    button.textContent = "保存中…";
    error.hidden = true;
    let saved = false;
    try {
      const response = await fetch(form.action, { method: "POST", headers: { Accept: "application/json" }, body });
      if (response.redirected) {
        location.assign(response.url);
        return;
      }
      if (response.ok) {
        const result = await response.json();
        const comment = form.closest(".mr-comment");
        comment.dataset.resolution = resolved ? "resolved" : "unresolved";
        comment.setAttribute("data-explicit-resolution", "");
        if (unresolvedCount) unresolvedCount.textContent = result.unresolvedCount ?? "刷新后查看";
        announcement.textContent = resolved ? "评论已标记为已解决。" : "已取消评论的已解决状态。";
        saved = true;
      } else {
        error.textContent = (await response.text()).trim();
        error.hidden = false;
      }
    } catch {
      error.textContent = "暂未确认评论状态，请重新加载详情后再试。";
      error.hidden = false;
    } finally {
      const focused = document.activeElement === button;
      form.removeAttribute("aria-busy");
      button.removeAttribute("aria-disabled");
      filterComments();
      if (saved && focused && button.closest("[hidden]")) commentFilter.focus();
    }
  });

  commentFilter.closest(".mr-comment-filter").hidden = false;
  commentFilter.addEventListener("change", changeFilter);
  window.addEventListener("pageshow", event => { if (event.persisted) changeFilter(); });
  changeFilter();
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

const favoritesPanel = document.querySelector("[data-mr-favorites]");
if (favoritesPanel) {
  const storageKey = "yunxiao-tickets.mr-favorites";
  const list = favoritesPanel.querySelector("[data-favorites-list]");
  const empty = favoritesPanel.querySelector("[data-favorites-empty]");
  const save = favoritesPanel.querySelector("[data-save-favorite]");
  const feedback = favoritesPanel.querySelector("[data-favorites-feedback]");
  const params = new URLSearchParams();
  const names = [];
  // Capture the server-rendered selection, even while a new query is loading.
  for (const id of ["mr-org", "mr-repo", "mr-status", "mr-author"]) {
    const select = document.getElementById(id);
    const option = select && Array.from(select.options).find(option => option.defaultSelected);
    if (option?.value) {
      params.set(select.name, option.value);
      names.push(option.textContent.trim());
    }
  }
  const current = { query: params.toString(), name: names.join(" · ") };
  let favorites = [];

  function showFavoriteFeedback(message, error = false) {
    feedback.className = error ? "mr-favorites-feedback" : "sr-only";
    feedback.textContent = message;
  }

  function readFavorites() {
    let stored;
    try {
      stored = localStorage.getItem(storageKey);
    } catch {
      showFavoriteFeedback("无法读取浏览器中的收藏。", true);
      return;
    }
    try {
      const entries = JSON.parse(stored);
      favorites = Array.isArray(entries) ? entries.filter(entry => entry &&
        typeof entry.query === "string" && typeof entry.name === "string" &&
        new URLSearchParams(entry.query).get("org")) : [];
    } catch {
      favorites = [];
    }
  }

  function writeFavorites(entries) {
    try {
      localStorage.setItem(storageKey, JSON.stringify(entries));
    } catch {
      showFavoriteFeedback("无法保存收藏，请检查浏览器存储设置。", true);
      return false;
    }
    favorites = entries;
    renderFavorites();
    return true;
  }

  function renderFavorites() {
    const saved = favorites.some(favorite => favorite.query === current.query);
    save.disabled = !params.has("org") || saved;
    save.querySelector("[data-favorite-star]").textContent = saved ? "★" : "☆";
    save.querySelector("[data-favorite-label]").textContent = saved ? "已收藏当前条件" : "收藏当前条件";
    empty.hidden = favorites.length > 0;
    list.replaceChildren(...favorites.map((favorite, index) => {
      const item = document.createElement("li");
      const link = document.createElement("a");
      link.href = "/merge-requests?" + favorite.query;
      link.textContent = favorite.name;
      link.title = favorite.name;
      if (favorite.query === current.query) link.setAttribute("aria-current", "true");
      const hasRepo = new URLSearchParams(favorite.query).has("repo");
      link.dataset.loadingTarget = hasRepo ? "mr-results" : "mr-filters";
      link.dataset.loadingMessage = hasRepo ? "正在按收藏条件查询…" : "正在加载仓库…";
      const remove = document.createElement("button");
      remove.className = "mr-favorite-remove";
      remove.type = "button";
      remove.textContent = "×";
      remove.setAttribute("aria-label", "移除收藏：" + favorite.name);
      remove.title = "移除收藏";
      remove.addEventListener("click", () => {
        readFavorites();
        if (!writeFavorites(favorites.filter(entry => entry.query !== favorite.query))) return;
        showFavoriteFeedback("已移除收藏：" + favorite.name);
        const next = list.children[index] || list.lastElementChild;
        (next?.firstElementChild || (save.disabled ? favoritesPanel.querySelector("h2") : save)).focus();
      });
      item.append(link, remove);
      return item;
    }));
  }

  function restoreFavorites() {
    readFavorites();
    renderFavorites();
  }

  save.addEventListener("click", () => {
    readFavorites();
    if (!params.has("org") || favorites.some(favorite => favorite.query === current.query)) {
      renderFavorites();
      return;
    }
    if (writeFavorites([current, ...favorites])) {
      showFavoriteFeedback("已收藏：" + current.name);
      list.firstElementChild.firstElementChild.focus();
    }
  });
  restoreFavorites();
  favoritesPanel.hidden = false;
  window.addEventListener("pageshow", restoreFavorites);
  window.addEventListener("storage", event => {
    if (event.key === storageKey || event.key === null) restoreFavorites();
  });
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
