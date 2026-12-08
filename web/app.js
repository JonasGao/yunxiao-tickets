for (const button of document.querySelectorAll("[data-toggle-password]")) {
  const input = document.getElementById(button.dataset.togglePassword);
  button.addEventListener("click", () => {
    const show = input.type === "password";
    input.type = show ? "text" : "password";
    button.textContent = show ? "隐藏" : "显示";
    button.setAttribute("aria-pressed", String(show));
  });
}

for (const form of document.querySelectorAll("[data-auto-submit]")) {
  const select = form.querySelector("select");
  select.addEventListener("change", () => form.requestSubmit());
}

const stickyHeading = document.querySelector("[data-sticky-heading]");
if (stickyHeading) {
  const topbar = stickyHeading.querySelector(".topbar");
  let topbarHeight = 0;
  let compact = false;

  function updateToolbar() {
    // Separate the two thresholds so the toolbar can resize without flickering.
    const threshold = compact ? Math.max(0, topbarHeight - 36) : topbarHeight;
    compact = window.scrollY > threshold;
    stickyHeading.classList.toggle("is-compact", compact);
  }

  function measureTopbar() {
    topbarHeight = topbar.offsetHeight;
    stickyHeading.style.setProperty("--topbar-height", topbarHeight + "px");
    updateToolbar();
  }

  new ResizeObserver(measureTopbar).observe(topbar);
  window.addEventListener("scroll", updateToolbar, { passive: true });
  window.addEventListener("pageshow", measureTopbar);
  measureTopbar();
}

const searchForm = document.querySelector("[data-search-form]");
if (searchForm) {
  const submit = searchForm.querySelector("button[type=submit]");
  const numberInput = searchForm.querySelector("#number");

  document.addEventListener("keydown", (event) => {
    if (event.key !== "/" || event.defaultPrevented || event.isComposing ||
        event.ctrlKey || event.altKey || event.metaKey || numberInput.disabled ||
        submit.disabled) {
      return;
    }
    const target = event.target;
    if (target !== numberInput && target instanceof HTMLElement &&
        (target.isContentEditable || target.closest("input, textarea, select, [role=textbox]"))) {
      return;
    }
    event.preventDefault();
    numberInput.focus({ preventScroll: true });
    numberInput.select();
  });

  searchForm.addEventListener("submit", () => {
    submit.disabled = true;
    submit.setAttribute("aria-busy", "true");
    submit.textContent = "查询中";
  });
  window.addEventListener("pageshow", () => {
    submit.disabled = false;
    submit.removeAttribute("aria-busy");
    submit.textContent = "查询";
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
