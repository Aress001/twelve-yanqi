"use strict";

(() => {
  const dialog = document.querySelector("#vnf-dialog");
  const frame = document.querySelector("#vnf-frame");
  const title = document.querySelector("#vnf-dialog-title");
  const panel = document.querySelector("#login-window-panel");
  const guide = document.querySelector("#login-window-guide");
  const status = document.querySelector("#login-window-status");
  const continueLink = document.querySelector("#continue-login");
  const compact = matchMedia("(max-width: 640px), (pointer: coarse)");
  let popup;
  let timer;
  let deadline = 0;
  let checking = false;
  let leaving = false;

  function stopWatching() {
    clearTimeout(timer);
    deadline = 0;
    if (popup && !popup.closed) popup.close();
    popup = undefined;
  }

  function complete() {
    if (leaving) return;
    leaving = true;
    stopWatching();
    location.replace("/dashboard");
  }

  function checkFrameStatus(target) {
    try {
      const url = new URL(target.location.href);
      if (url.origin === location.origin) {
        const outcome = url.searchParams.get("login");
        if (outcome === "cancelled") return "已取消授权，可以重新登录。";
        if (outcome) return "暂时无法完成登录，请重试。";
      }
    } catch {
      // OAuth pages on another origin cannot be read.
    }
    return "";
  }

  async function checkSession() {
    if (checking || leaving || !dialog.open) return;
    checking = true;
    clearTimeout(timer);
    try {
      const response = await fetch("/api/session", { cache: "no-store" });
      if (response.ok && (await response.json()).logged_in) {
        complete();
        return;
      }
      const message = checkFrameStatus(popup || frame.contentWindow);
      if (message) {
        status.textContent = message;
        stopWatching();
      }
    } catch {
      // The next poll or focus event can recover from a temporary connection issue.
    } finally {
      checking = false;
      if (deadline && !leaving && dialog.open) {
        if (Date.now() < deadline) timer = setTimeout(checkSession, document.hidden ? 3000 : 1200);
        else {
          stopWatching();
          status.textContent = "授权等待已超时，请重新发起登录。";
        }
      }
    }
  }

  for (const link of document.querySelectorAll("#open-vnf, #open-qq")) {
    link.addEventListener("click", (event) => {
      event.preventDefault();
      stopWatching();
      const qq = link.id === "open-qq";
      const embedded = !qq && dialog.dataset.embedded === "true";
      title.textContent = qq ? "QQ 登录" : "VNF 账号登录";
      status.textContent = "";
      panel.hidden = embedded;
      frame.hidden = !embedded;
      continueLink.href = link.href;
      guide.textContent = compact.matches
        ? "完成授权后，会回到十二盐器活动中控。"
        : "授权完成后，登录窗口会关闭，你可以继续在这里使用十二盐器。";
      dialog.showModal();
      if (embedded) frame.src = link.href;
      else continueLink.focus({ preventScroll: true });
    });
  }

  continueLink.addEventListener("click", (event) => {
    if (compact.matches) return;
    event.preventDefault();
    stopWatching();
    const target = new URL(continueLink.href);
    const opened = window.open("about:blank", "_blank", "popup,width=520,height=680");
    if (!opened) {
      location.assign(target.href);
      return;
    }
    opened.opener = null;
    if (target.pathname === "/auth/qq") target.searchParams.set("popup", "1");
    popup = opened;
    deadline = Date.now() + 10 * 60 * 1000;
    opened.location.replace(target.href);
    status.textContent = "正在等待授权完成…";
    checkSession();
  });

  frame.addEventListener("load", () => {
    if (!frame.hidden) checkSession();
  });
  dialog.addEventListener("close", () => {
    stopWatching();
    frame.hidden = true;
    frame.src = "about:blank";
  });
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden) checkSession();
  });
  window.addEventListener("focus", checkSession);
  if ("BroadcastChannel" in window) {
    const channel = new BroadcastChannel("yanqi-login");
    channel.addEventListener("message", ({ data }) => {
      if (data === "session-changed") checkSession();
    });
  }
})();
