"use strict";

async function renderNominationPoster(works, accountName, signal) {
  const canvas = document.createElement("canvas");
  const ctx = canvas.getContext("2d");
  const fontFamily = '"Microsoft YaHei UI", "PingFang SC", "Noto Sans CJK SC", sans-serif';
  const ink = "#202523";
  const green = "#31553e";
  const muted = "#555d57";
  const border = "#d9ded9";
  async function loadArt(src) {
    if (signal.aborted) return null;
    const img = new Image();
    const cancel = () => img.removeAttribute("src");
    signal.addEventListener("abort", cancel, { once: true });
    img.src = src;
    try {
      await img.decode();
      return img;
    } catch {
      return null;
    } finally {
      signal.removeEventListener("abort", cancel);
    }
  }
  async function workArt() {
    const images = [];
    for (let index = 0; index < works.length; index += 4) {
      if (signal.aborted) break;
      const batch = works.slice(index, index + 4);
      images.push(...await Promise.all(batch.map((work) => loadArt("/api/nomination/draft/" + work.id + "/artwork"))));
    }
    return images;
  }
  const [logo, chibi, artwork] = await Promise.all([
    loadArt("/poster-emblem.png"), loadArt("/chibi/chibi-127.webp"), workArt(),
  ]);
  if (signal.aborted) throw new DOMException("Preview cancelled", "AbortError");

  function font(size, weight = 400) {
    ctx.font = weight + " " + size + "px " + fontFamily;
  }

  function text(value, x, y, size, weight, color = ink) {
    font(size, weight);
    ctx.fillStyle = color;
    ctx.fillText(value, x, y);
  }

  function panel(x, y, width, height, radius, color, outline) {
    ctx.beginPath();
    if (ctx.roundRect) ctx.roundRect(x, y, width, height, radius);
    else ctx.rect(x, y, width, height);
    ctx.fillStyle = color;
    ctx.fill();
    if (outline) {
      ctx.lineWidth = 2;
      ctx.strokeStyle = outline;
      ctx.stroke();
    }
  }

  function cover(context, image, x, y, width, height) {
    const factor = Math.max(width / image.naturalWidth, height / image.naturalHeight);
    const imageWidth = image.naturalWidth * factor;
    const imageHeight = image.naturalHeight * factor;
    context.drawImage(image, x + (width - imageWidth) / 2, y + (height - imageHeight) * .34, imageWidth, imageHeight);
  }

  function drawArtwork(image, x, y, width, height) {
    if (image.naturalWidth / image.naturalHeight >= 1.35) {
      cover(ctx, image, x, y, width, height);
      return;
    }
    ctx.save();
    ctx.filter = "blur(15px)";
    cover(ctx, image, x - 18, y - 18, width + 36, height + 36);
    ctx.restore();

    // Keep the sharper portrait crop on the right, blended into its own backdrop.
    const layer = document.createElement("canvas");
    layer.width = width;
    layer.height = height;
    const layerContext = layer.getContext("2d");
    cover(layerContext, image, width * .4, 0, width * .6, height);
    layerContext.globalCompositeOperation = "destination-in";
    const blend = layerContext.createLinearGradient(width * .4, 0, width * .64, 0);
    blend.addColorStop(0, "transparent");
    blend.addColorStop(1, "#000");
    layerContext.fillStyle = blend;
    layerContext.fillRect(0, 0, width, height);
    ctx.drawImage(layer, x, y);
  }

  function wrapTitle(title) {
    const normalized = title.replace(/\s+/g, " ").trim();
    const segmenter = typeof Intl.Segmenter === "function" ? new Intl.Segmenter("zh", { granularity: "word" }) : null;
    const chunks = segmenter ? Array.from(segmenter.segment(normalized), ({ segment }) => segment) : Array.from(normalized);
    const lines = [];
    let line = "";
    for (const unit of chunks.flatMap((chunk) => ctx.measureText(chunk).width > 855 ? Array.from(chunk) : [chunk])) {
      if (line && ctx.measureText(line + unit).width > 855) {
        lines.push(line.trimEnd());
        line = "";
      }
      line = line ? line + unit : unit.trimStart();
    }
    if (line) lines.push(line.trimEnd());
    return lines;
  }

  const titleSize = works.length > 8 ? 38 : 42;
  const lineHeight = titleSize + 8;
  const baseHeight = works.length > 8 ? 192 : works.length > 4 ? 208 : 228;
  font(titleSize, 800);
  const rows = works.map((work, index) => {
    const lines = wrapTitle(work.title);
    return { work, lines, image: artwork[index], height: Math.max(baseHeight, 90 + lines.length * lineHeight) };
  });
  const width = 1080;
  const listTop = 264;
  const gap = 12;
  const listHeight = rows.reduce((height, row) => height + row.height, 0) + Math.max(0, rows.length - 1) * gap;
  const height = listTop + listHeight + 88;
  const scale = Math.min(1, 4000 / height);
  canvas.width = Math.round(width * scale);
  canvas.height = Math.round(height * scale);
  ctx.scale(scale, scale);
  ctx.fillStyle = "#f6f6f4";
  ctx.fillRect(0, 0, width, height);

  panel(48, 38, 984, 168, 14, "#fff", border);
  if (logo) ctx.drawImage(logo, 72, 54, 64, 64);
  text("十二盐器", 151, 83, 29, 800, green);
  text("盐城工学院视觉小说同好会", 152, 108, 20, 500, muted);
  const heading = "我的提名名单";
  text(heading, 72, 175, 54, 800);
  const name = accountName?.replace(/\s+/g, " ").trim();
  if (name) {
    const dividerX = 72 + ctx.measureText(heading).width + 28;
    const nameX = dividerX + 17;
    const availableWidth = 829 - nameX;
    ctx.fillStyle = border;
    ctx.fillRect(dividerX, 151, 2, 26);
    const label = "提名者 · " + name;
    font(21, 600);
    let visibleLabel = label;
    if (ctx.measureText(label).width > availableWidth) {
      visibleLabel = "";
      const segmenter = typeof Intl.Segmenter === "function" ? new Intl.Segmenter() : null;
      const characters = segmenter ? Array.from(segmenter.segment(label), ({ segment }) => segment) : Array.from(label);
      for (const character of characters) {
        if (ctx.measureText(visibleLabel + character + "…").width > availableWidth) break;
        visibleLabel += character;
      }
      visibleLabel = visibleLabel.trimEnd() + "…";
    }
    text(visibleLabel, nameX, 171, 21, 600, green);
  }
  if (chibi) ctx.drawImage(chibi, 855, 48, 144, 144);

  text("提名作品", 51, 246, 28, 800);
  ctx.textAlign = "right";
  text(works.length + " 部", 1029, 246, 25, 700, green);
  ctx.textAlign = "left";

  let y = listTop;
  for (const { work, lines, image, height: rowHeight } of rows) {
    ctx.save();
    const tint = ctx.createLinearGradient(48, y + rowHeight, 1032, y);
    tint.addColorStop(0, "#142320");
    tint.addColorStop(1, work.source === "bangumi" ? "#698364" : "#5b7580");
    panel(48, y, 984, rowHeight, 12, tint);
    ctx.clip();
    if (image) {
      drawArtwork(image, 48, y, 984, rowHeight);
    } else {
      ctx.strokeStyle = "#f3fae02d";
      ctx.lineWidth = 2;
      ctx.beginPath();
      for (let line = 0; line < 4; line++) {
        const x = 790 + line * 42;
        ctx.moveTo(x, y);
        ctx.lineTo(x - rowHeight * .55, y + rowHeight);
      }
      ctx.stroke();
    }

    const sideShade = ctx.createLinearGradient(48, 0, 1032, 0);
    sideShade.addColorStop(0, "#0c171ce0");
    sideShade.addColorStop(.45, "#0c171c70");
    sideShade.addColorStop(1, "#0c171c08");
    const bottomShade = ctx.createLinearGradient(0, y, 0, y + rowHeight);
    bottomShade.addColorStop(0, "#10182000");
    bottomShade.addColorStop(.44, "#10182012");
    bottomShade.addColorStop(1, "#101820f7");
    for (const shade of [sideShade, bottomShade]) {
      ctx.fillStyle = shade;
      ctx.fillRect(48, y, 984, rowHeight);
    }

    const titleTop = y + rowHeight - 26 - Math.max(0, lines.length - 1) * lineHeight;
    const source = (work.source === "bangumi" ? "Bangumi" : "VNDB") + " · " + work.source_id;
    panel(83, titleTop - titleSize - 25, 23, 3, 1, "#dae68f");
    text(source, 116, titleTop - titleSize - 18, 20, 700, "#e5ef9f");
    ctx.shadowColor = "#101820a0";
    ctx.shadowBlur = 7;
    lines.forEach((line, index) => text(line, 83, titleTop + index * lineHeight, titleSize, 800, "#fffef8"));
    ctx.restore();
    y += rowHeight + gap;
  }
  ctx.fillStyle = border;
  ctx.fillRect(48, y + 10, 984, 2);
  text("按加入顺序展示", 50, y + 41, 21, 500, muted);
  ctx.textAlign = "right";
  text("十二盐器 · 提名阶段", 1031, y + 41, 21, 600, green);

  const blob = await new Promise((resolve, reject) => {
    canvas.toBlob((blob) => {
      if (blob) resolve(blob);
      else reject(new Error("Could not encode nomination PNG"));
    }, "image/png");
  });
  return { canvas, blob };
}
