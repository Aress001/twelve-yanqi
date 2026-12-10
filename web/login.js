"use strict";

const loginStatus = document.querySelector("#login-status");

// 登录成功后弹窗里已经是中控页：先让弹窗撑满成整页，并在 iframe 里播完入场动画，
// 再跳转。这样跳转前后画面一致，不会出现"刷新一下"的生硬感。
function leaveToDashboard() {
  const dialog = document.querySelector("#vnf-dialog");
  const frame = document.querySelector("#vnf-frame");
  const expanding = Boolean(dialog && dialog.open && frame && !frame.hidden);
  if (!expanding) {
    window.location.replace("/");
    return;
  }
  document.documentElement.classList.add("is-leaving");
  try {
    const doc = frame && frame.contentDocument;
    if (doc && doc.documentElement) {
      doc.documentElement.classList.add("is-arriving");
      // 冻结壁纸的循环推近，避免跳转前后画面跳一下
      const freeze = doc.createElement("style");
      freeze.textContent = ".event-art img{animation:none !important;scale:1.05 !important}";
      doc.head.append(freeze);
    }
  } catch (error) {
    // iframe 还不可访问时直接按原节奏跳转
  }
  setTimeout(() => window.location.replace("/"), 1350);
}
let signInWindow;
let checkTimer;
const vnfDialog = document.querySelector("#vnf-dialog");
const vnfFrame = document.querySelector("#vnf-frame");
const vnfDialogTitle = document.querySelector("#vnf-dialog-title");
const popupLink = vnfDialog.querySelector("[data-home-login]");
const popupStatus = vnfDialog.querySelector("#login-window-status") || loginStatus;
const embedded = vnfDialog.dataset.embedded === "true";
for (const link of document.querySelectorAll("#open-vnf, #open-qq")) {
  link.addEventListener("click", (event) => {
    event.preventDefault();
    const qq = link.id === "open-qq";
    vnfDialogTitle.textContent = qq ? "QQ 登录" : "VNF 账号登录";
    vnfFrame.title = qq ? "QQ 授权登录" : "VNF 账号登录";
    vnfFrame.classList.toggle("qq-frame", qq);
    vnfDialog.showModal();
    if (embedded) {
      vnfFrame.src = link.href;
    } else {
      popupLink.href = link.href;
      popupStatus.textContent = "";
      popupLink.focus({ preventScroll: true });
    }
  });
}
vnfDialog.addEventListener("close", async () => {
  if (!embedded) {
    stopChecking();
    return;
  }
  // Keep the embedded page visible during the exit transition.
  await Promise.allSettled(vnfDialog.getAnimations().map((animation) => animation.finished));
  if (!vnfDialog.open) vnfFrame.src = "about:blank";
});
vnfFrame.addEventListener("load", async () => {
  if (!embedded || !vnfDialog.open) return;
  try {
    const response = await fetch("/api/session", { cache: "no-store" });
    if (response.ok && (await response.json()).logged_in) leaveToDashboard();
  } catch {
    loginStatus.textContent = "暂时无法检查登录状态，请重试。";
  }
});

function stopChecking() {
  clearTimeout(checkTimer);
  if (signInWindow && !signInWindow.closed) signInWindow.close();
  signInWindow = undefined;
}

async function checkLogin(popup) {
  if (signInWindow !== popup) return;
  try {
    const response = await fetch("/api/session", { cache: "no-store" });
    if (response.ok && (await response.json()).logged_in) {
      if (signInWindow !== popup) return;
      stopChecking();
      leaveToDashboard();
      return;
    }
  } catch {
    // A transient network failure can be retried while the login window is open.
  }
  if (signInWindow !== popup) return;
  if (popup.closed) {
    stopChecking();
    popupStatus.textContent = "登录窗口已关闭，可以重试。";
    return;
  }
  try {
    const result = new URL(popup.location.href);
    const status = result.origin === location.origin && result.searchParams.get("login");
    if (status) {
      stopChecking();
      popupStatus.textContent = status === "cancelled" ? "已取消授权。" : "暂时无法完成登录，请重试。";
      return;
    }
  } catch {
    // The login window is on VNF or QQ until authorization returns.
  }
  checkTimer = setTimeout(() => checkLogin(popup), 900);
}

for (const link of document.querySelectorAll("[data-home-login]")) {
  link.addEventListener("click", (event) => {
    event.preventDefault();
    stopChecking();
    const popup = window.open("about:blank", "_blank", "popup,width=520,height=680");
    if (!popup) {
      popupStatus.textContent = "浏览器拦截了登录窗口，请允许弹出窗口后重试。";
      return;
    }
    popup.opener = null;
    signInWindow = popup;
    popup.location.replace(link.href);
    popupStatus.textContent = "请在登录窗口完成授权。";
    checkTimer = setTimeout(() => checkLogin(popup), 900);
  });
}
