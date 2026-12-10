"use strict";

function catalogCoverImage(work, lazy = true) {
  const image = new Image();
  image.alt = "";
  if (lazy) image.loading = "lazy";
  image.referrerPolicy = "no-referrer";
  let sourceURL;
  try {
    sourceURL = new URL(work.cover_url);
  } catch {
    return null;
  }
  const direct = sourceURL.href;
  const useSiteCover = work.source === "bangumi" && sourceURL.origin === "https://lain.bgm.tv";
  let retried = !useSiteCover;
  image.addEventListener("error", () => {
    if (retried) {
      image.remove();
      return;
    }
    retried = true;
    image.src = direct;
  });
  image.src = useSiteCover ? "/api/catalog/bangumi-cover?path=" + encodeURIComponent(sourceURL.pathname) : direct;
  return image;
}

function workDetailsTrigger(work) {
  const button = document.createElement("button");
  button.type = "button";
  button.className = "work-details-trigger";
  button.textContent = work.title;
  button.title = work.title;
  button.dataset.work = work.source + ":" + work.source_id;
  button.setAttribute("aria-haspopup", "dialog");
  button.setAttribute("aria-controls", "work-details");
  button.addEventListener("click", () => {
    document.dispatchEvent(new CustomEvent("yanqi:workdetails", { detail: { work, button } }));
  });
  return button;
}

(() => {
  const dialog = document.querySelector("#work-details");
  if (!dialog) return;
  const source = dialog.querySelector(".work-details-source");
  const title = dialog.querySelector("h2");
  const original = dialog.querySelector(".work-details-original");
  const body = dialog.querySelector(".work-details-body");
  const cover = dialog.querySelector(".work-details-cover");
  const fields = dialog.querySelector(".work-details-fields");
  const status = dialog.querySelector(".work-details-status");
  const summary = dialog.querySelector(".work-details-summary");
  const synopsis = summary.querySelector("p");
  const retry = dialog.querySelector(".work-details-retry");
  const link = dialog.querySelector(".work-details-link");
  const sourceNames = { bangumi: "Bangumi", vndb: "VNDB" };
  let selectedWork;
  let trigger;
  let request;

  function render(work) {
    const label = sourceNames[work.source];
    source.textContent = label + " · " + work.source_id;
    title.textContent = work.title;
    original.textContent = work.original_title || "";
    original.hidden = !original.textContent || original.textContent === work.title;
    link.textContent = "在 " + label + " 查看 ↗";
    link.href = work.source === "bangumi" ? "https://bgm.tv/subject/" + work.source_id : "https://vndb.org/" + work.source_id;

    if (work.cover_url !== cover.dataset.url) {
      cover.dataset.url = work.cover_url || "";
      cover.textContent = "暂无封面";
      if (work.cover_url) {
        const image = catalogCoverImage(work, false);
        if (image) cover.append(image);
      }
    }

    fields.replaceChildren();
    for (const field of work.fields || []) {
      const pair = document.createElement("div");
      const term = document.createElement("dt");
      const value = document.createElement("dd");
      term.textContent = field.label;
      value.textContent = field.value;
      pair.append(term, value);
      fields.append(pair);
    }
    fields.hidden = fields.children.length === 0;
    synopsis.textContent = work.summary || "";
    summary.hidden = !work.summary;
  }

  async function load(work) {
    request?.abort();
    const controller = new AbortController();
    request = controller;
    status.hidden = false;
    status.textContent = "正在读取作品详情…";
    retry.hidden = true;
    try {
      const path = [work.source, work.source_id].map(encodeURIComponent).join("/");
      const response = await fetch("/api/catalog/works/" + path, { signal: controller.signal });
      if (!response.ok) throw new Error("Catalog details unavailable");
      const details = await response.json();
      if (controller.signal.aborted || !dialog.open) return;
      render({ ...details, cover_url: details.cover_url || work.cover_url });
      status.hidden = Boolean(details.summary || details.fields?.length);
      if (!status.hidden) status.textContent = "来源暂未提供更多资料。";
    } catch {
      if (controller.signal.aborted || !dialog.open) return;
      status.textContent = "暂时无法读取详情，可重试或前往来源查看。";
      retry.hidden = false;
    }
  }

  document.addEventListener("yanqi:workdetails", ({ detail }) => {
    selectedWork = detail.work;
    trigger = detail.button;
    render(selectedWork);
    if (!dialog.open) dialog.showModal();
    body.scrollTop = 0;
    load(selectedWork);
  });
  retry.addEventListener("click", () => load(selectedWork));
  dialog.addEventListener("close", () => {
    if (dialog.open) return;
    request?.abort();
    if (trigger && !trigger.closest("[hidden]") && !trigger.isConnected) {
      const replacement = Array.from(document.querySelectorAll(".work-details-trigger"))
        .find((button) => button.dataset.work === trigger.dataset.work && button.getClientRects().length);
      replacement?.focus({ preventScroll: true });
    }
  });
})();
