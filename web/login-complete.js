"use strict";

history.replaceState(null, "", "/dashboard");
if ("BroadcastChannel" in window) {
  const channel = new BroadcastChannel("yanqi-login");
  channel.postMessage("session-changed");
  channel.close();
}
window.close();
