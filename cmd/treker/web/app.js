"use strict";

const BASEMAPS = [
  { id: "osm", name: "Схема (OpenStreetMap)", url: "https://tile.openstreetmap.org/{z}/{x}/{y}.png", attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a>', maxNativeZoom: 19 },
  { id: "esri_imagery", name: "Спутник (Esri)", url: "https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}", attribution: "Esri, Maxar, Earthstar Geographics", maxNativeZoom: 18 },
  { id: "esri_hybrid", name: "Спутник с подписями (Esri)", url: "https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}", overlay: "https://server.arcgisonline.com/ArcGIS/rest/services/Reference/World_Boundaries_and_Places/MapServer/tile/{z}/{y}/{x}", attribution: "Esri, Maxar, Earthstar Geographics", maxNativeZoom: 18 },
  { id: "s2cloudless", name: "Спутник Sentinel-2 (EOX)", url: "https://tiles.maps.eox.at/wmts/1.0.0/s2cloudless-2020_3857/default/GoogleMapsCompatible/{z}/{y}/{x}.jpg", attribution: "Sentinel-2 cloudless 2020 by EOX", maxNativeZoom: 18 },
  { id: "esri_topo", name: "Рельеф (Esri)", url: "https://server.arcgisonline.com/ArcGIS/rest/services/World_Topo_Map/MapServer/tile/{z}/{y}/{x}", attribution: "Esri, HERE, Garmin, FAO, NOAA, USGS", maxNativeZoom: 18 },
  { id: "opentopo", name: "Топография (OpenTopoMap)", url: "https://{s}.tile.opentopomap.org/{z}/{x}/{y}.png", attribution: "OpenStreetMap, SRTM | OpenTopoMap", subdomains: "abc", maxNativeZoom: 17 },
  { id: "esri_street", name: "Улицы (Esri)", url: "https://server.arcgisonline.com/ArcGIS/rest/services/World_Street_Map/MapServer/tile/{z}/{y}/{x}", attribution: "Esri, HERE, Garmin, USGS, NGA", maxNativeZoom: 18 },
  { id: "esri_gray", name: "Светло-серая (Esri)", url: "https://server.arcgisonline.com/ArcGIS/rest/services/Canvas/World_Light_Gray_Base/MapServer/tile/{z}/{y}/{x}", attribution: "Esri, HERE, Garmin, NGA, USGS", maxNativeZoom: 16 },
  { id: "esri_dark_gray", name: "Тёмно-серая (Esri)", url: "https://server.arcgisonline.com/ArcGIS/rest/services/Canvas/World_Dark_Gray_Base/MapServer/tile/{z}/{y}/{x}", attribution: "Esri, HERE, Garmin, NGA, USGS", maxNativeZoom: 16 }
];
const EMPTY_TILE = "data:image/gif;base64,R0lGODlhAQABAAAAACH5BAEKAAEALAAAAAABAAEAAAICTAEAOw==";
const EARTH_M = 6371000;

const map = L.map("map", {
  zoomDelta: 0.25,
  zoomSnap: 0.25,
  maxZoom: 19,
  preferCanvas: true,
  wheelDebounceTime: 140,
  wheelPxPerZoomLevel: 110,
  fadeAnimation: false,
  markerZoomAnimation: false,
  doubleClickZoom: false,
  attributionControl: false
}).setView([55.75, 37.62], 4);

const baseGroup = L.layerGroup().addTo(map);
const tracksGroup = L.layerGroup().addTo(map);
const measureGroup = L.layerGroup().addTo(map);

const mapEl = document.getElementById("map");
const leaderCanvas = document.createElement("canvas");
leaderCanvas.id = "leaders";
const labelRoot = document.createElement("div");
labelRoot.id = "labels";
const readout = document.createElement("div");
readout.id = "readout";
readout.hidden = true;
const zoomRect = document.createElement("div");
zoomRect.id = "zoombox";
zoomRect.hidden = true;
const selectLayer = document.createElement("div");
selectLayer.id = "selects";
mapEl.append(leaderCanvas, labelRoot, readout, zoomRect, selectLayer);

let lastView = { tracks: [], showComments: false };
let selected = 0;
let picked = new Set();
let listDrag = null;
let suppressClick = false;
let basemapId = "osm";
let tool = "";
let pending = null;
let pendingMarker = null;
let measurements = [];
let measureSeq = 1;
let freeCoords = [];
let freeSeq = 1;
let drag = null;
let zoomDrag = null;
let selectDrag = null;
let selections = [];

function basemap() {
  return BASEMAPS.find(function (item) { return item.id === basemapId; }) || BASEMAPS[0];
}

function tileLayer(url, spec) {
  const options = { maxZoom: 19, maxNativeZoom: spec.maxNativeZoom, attribution: spec.attribution, errorTileUrl: EMPTY_TILE };
  if (spec.subdomains) options.subdomains = spec.subdomains;
  return L.tileLayer(url, options);
}

function applyBasemap(id) {
  basemapId = id;
  baseGroup.clearLayers();
  const spec = basemap();
  tileLayer(spec.url, spec).addTo(baseGroup);
  if (spec.overlay) tileLayer(spec.overlay, spec).addTo(baseGroup);
}

const basemapSelect = document.getElementById("basemap");
BASEMAPS.forEach(function (spec) {
  const option = document.createElement("option");
  option.value = spec.id;
  option.textContent = spec.name;
  basemapSelect.appendChild(option);
});
applyBasemap("osm");

function escapeHtml(value) {
  return String(value).replace(/[&<>"']/g, function (ch) {
    return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[ch];
  });
}

function distanceMeters(a, b) {
  const p1 = a.lat * Math.PI / 180;
  const p2 = b.lat * Math.PI / 180;
  const dp = (b.lat - a.lat) * Math.PI / 180;
  const dl = (b.lon - a.lon) * Math.PI / 180;
  const h = Math.sin(dp / 2) ** 2 + Math.cos(p1) * Math.cos(p2) * Math.sin(dl / 2) ** 2;
  return 2 * EARTH_M * Math.asin(Math.min(1, Math.sqrt(h)));
}

function formatDistance(meters) {
  if (meters < 1000) return meters.toFixed(1) + " м";
  return (meters / 1000).toFixed(1) + " км";
}

function setStatus(view) {
  const bar = document.getElementById("status");
  bar.textContent = (view && view.status) || "";
  bar.className = view && view.error ? "err" : "";
}

function note(text) {
  setStatus({ status: text, error: false });
}

function fail(error) {
  setStatus({ status: String((error && error.message) || error), error: true });
}

function call(name, args) {
  const fn = window[name];
  if (typeof fn !== "function") return Promise.reject(new Error("Нет связи с программой: " + name));
  return fn.apply(window, args);
}

window.addEventListener("error", function (event) {
  setStatus({ status: "Ошибка страницы: " + event.message, error: true });
});

function visiblePoints() {
  const points = [];
  (lastView.tracks || []).forEach(function (track) {
    if (!track.visible) return;
    track.points.forEach(function (point) { points.push(point); });
  });
  return points;
}

function drawTracks() {
  tracksGroup.clearLayers();
  (lastView.tracks || []).forEach(function (track) {
    if (!track.visible || !track.points.length) return;
    const latlngs = track.points.map(function (point) { return [point.lat, point.lon]; });
    if (latlngs.length > 1 && track.showLine !== false) {
      L.polyline(latlngs, {
        color: track.lineColor,
        weight: track.lineWidth,
        opacity: track.lineOpacity
      }).addTo(tracksGroup);
    }
    track.points.forEach(function (point) {
      const marker = L.circleMarker([point.lat, point.lon], {
        radius: track.pointRadius,
        color: track.pointColor,
        weight: 1,
        fillColor: track.pointColor,
        fillOpacity: track.pointOpacity,
        opacity: 1
      });
      const text = point.lat.toFixed(6) + ", " + point.lon.toFixed(6) + (point.comment ? "\n" + point.comment : "");
      marker.bindTooltip(escapeHtml(text).replace(/\n/g, "<br>"), { direction: "top", opacity: 0.95 });
      marker.addTo(tracksGroup);
    });
  });
}

function renderList() {
  const list = document.getElementById("list");
  const tracks = lastView.tracks || [];
  list.replaceChildren();
  document.getElementById("empty").hidden = tracks.length > 0;
  const alive = new Set(tracks.map(function (track) { return track.id; }));
  picked = new Set([...picked].filter(function (id) { return alive.has(id); }));
  if (!alive.has(selected)) selected = tracks.length ? tracks[0].id : 0;
  tracks.forEach(function (track) {
    const item = document.createElement("li");
    item.dataset.id = String(track.id);
    if (picked.has(track.id) || track.id === selected) item.className = "selected";
    const box = document.createElement("input");
    box.type = "checkbox";
    box.checked = !!track.visible;
    box.title = "Показать или скрыть трек";
    box.addEventListener("mousedown", function (event) { event.stopPropagation(); });
    box.addEventListener("click", function (event) { event.stopPropagation(); });
    box.addEventListener("change", function () {
      call("setVisible", [track.id, box.checked]).then(function (view) { show(view, false); }).catch(fail);
    });
    const name = document.createElement("div");
    name.className = "name";
    name.textContent = track.name;
    const meta = document.createElement("div");
    meta.className = "meta";
    meta.textContent = track.count + " точек · " + track.length;
    item.append(box, name, meta);
    item.addEventListener("mousedown", function (event) {
      if (event.button !== 0 || event.ctrlKey) return;
      listDrag = { id: track.id, y: event.clientY, moved: false };
    });
    item.addEventListener("click", function (event) {
      if (suppressClick) {
        suppressClick = false;
        return;
      }
      if (event.ctrlKey) {
        if (!picked.size && selected) picked.add(selected);
        if (picked.has(track.id)) picked.delete(track.id);
        else picked.add(track.id);
        selected = track.id;
      } else {
        picked = new Set([track.id]);
        selected = track.id;
      }
      renderList();
    });
    list.appendChild(item);
  });
}

function clearDropMarks() {
  document.querySelectorAll("#list li").forEach(function (item) {
    item.classList.remove("drop-before", "drop-after", "dragging");
  });
}

function sizeCanvas() {
  const size = map.getSize();
  const dpr = window.devicePixelRatio || 1;
  leaderCanvas.width = Math.max(1, Math.round(size.x * dpr));
  leaderCanvas.height = Math.max(1, Math.round(size.y * dpr));
  leaderCanvas.style.width = size.x + "px";
  leaderCanvas.style.height = size.y + "px";
}

function labelItems() {
  const items = [];
  (lastView.tracks || []).forEach(function (track) {
    if (!track.visible) return;
    track.points.forEach(function (point, index) {
      if (lastView.showComments && point.comment) {
        items.push({
          kind: "comment", trackId: track.id, index: index,
          lat: point.lat, lon: point.lon, text: point.comment,
          ox: point.commentX, oy: point.commentY,
          color: track.lineColor, font: track.fontSize
        });
      }
      if (point.showCoords) {
        items.push({
          kind: "coord", trackId: track.id, index: index,
          lat: point.lat, lon: point.lon,
          text: point.lat.toFixed(6) + "\n" + point.lon.toFixed(6),
          ox: point.coordX, oy: point.coordY,
          color: "#111111", font: track.fontSize, multiline: true
        });
      }
    });
  });
  freeCoords.forEach(function (plate) {
    items.push({
      kind: "free", freeId: plate.id, lat: plate.lat, lon: plate.lon,
      text: plate.lat.toFixed(6) + "\n" + plate.lon.toFixed(6),
      ox: plate.ox, oy: plate.oy, color: "#111111", font: 12, plate: plate, multiline: true
    });
  });
  return items;
}

function layoutLabels() {
  sizeCanvas();
  const dpr = window.devicePixelRatio || 1;
  const ctx = leaderCanvas.getContext("2d");
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.clearRect(0, 0, leaderCanvas.width, leaderCanvas.height);
  labelRoot.replaceChildren();
  labelItems().forEach(function (item) {
    const origin = map.latLngToContainerPoint([item.lat, item.lon]);
    const tag = document.createElement("div");
    tag.className = item.kind === "comment" ? "tag" : "tag plate";
    tag.textContent = item.text;
    tag.style.left = (origin.x + item.ox) + "px";
    tag.style.top = (origin.y + item.oy) + "px";
    tag.style.fontSize = (item.font || 12) + "px";
    tag.dataset.kind = item.kind;
    if (item.freeId) tag.dataset.freeId = String(item.freeId);
    tag.addEventListener("mousedown", function (event) {
      if (event.button !== 0) return;
      event.preventDefault();
      event.stopPropagation();
      drag = { item: item, x: event.clientX, y: event.clientY, ox: item.ox, oy: item.oy };
    });
    tag.addEventListener("contextmenu", function (event) {
      event.preventDefault();
      event.stopPropagation();
      if (item.kind === "free") openMenu(event, { freeId: item.freeId });
    });
    labelRoot.appendChild(tag);
    const rect = tag.getBoundingClientRect();
    const mapRect = mapEl.getBoundingClientRect();
    const lx = rect.left - mapRect.left;
    const ly = rect.top - mapRect.top;
    ctx.beginPath();
    ctx.moveTo(origin.x, origin.y);
    ctx.lineTo(lx, ly + rect.height / 2);
    ctx.lineCap = "round";
    if (item.kind === "comment") {
      ctx.strokeStyle = item.color || "#ff3b30";
      ctx.lineWidth = 1;
      ctx.stroke();
    } else {
      ctx.strokeStyle = "#ffffff";
      ctx.lineWidth = 4;
      ctx.stroke();
      ctx.beginPath();
      ctx.moveTo(origin.x, origin.y);
      ctx.lineTo(lx, ly + rect.height / 2);
      ctx.strokeStyle = "#111111";
      ctx.lineWidth = 2;
      ctx.stroke();
    }
    if (item.kind === "free" || item.kind === "coord") {
      ctx.beginPath();
      ctx.arc(origin.x, origin.y, 2.5, 0, Math.PI * 2);
      ctx.fillStyle = "#111111";
      ctx.fill();
      ctx.lineWidth = 1.5;
      ctx.strokeStyle = "#ffffff";
      ctx.stroke();
    }
  });
}

function show(view, fit) {
  if (view && view.demDir) document.getElementById("dempath").textContent = view.demDir;
  if (!view || !view.tracks) return;
  lastView = view;
  drawTracks();
  renderList();
  setStatus(view);
  layoutLabels();
  applyCursor();
  if (view.select) selected = view.select;
  if ((fit || view.fit) && visiblePoints().length) {
    const bounds = L.latLngBounds(visiblePoints().map(function (point) { return [point.lat, point.lon]; }));
    map.fitBounds(bounds, { padding: [28, 28], maxZoom: 14 });
  }
}

function selectedTrack() {
  return (lastView.tracks || []).find(function (track) { return track.id === selected; }) || null;
}

let ctrlHeld = false;
let altHeld = false;
const zoomCursor = "url(\"data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='32' height='32'%3E%3Cpath d='M2 2 L11 6 L6 11 Z' fill='%23111' stroke='%23fff' stroke-width='1'/%3E%3Cline x1='8' y1='8' x2='14' y2='14' stroke='%23111' stroke-width='2'/%3E%3Ccircle cx='21' cy='21' r='8' fill='%23fff' stroke='%23111' stroke-width='2'/%3E%3Ctext x='21' y='25' text-anchor='middle' font-size='12' font-family='Segoe UI,sans-serif' font-weight='700' fill='%23111'%3Ez%3C/text%3E%3C/svg%3E\") 2 2, crosshair";

function applyCursor() {
  const el = map.getContainer();
  if (altHeld) el.style.cursor = zoomCursor;
  else if (tool || ctrlHeld) el.style.cursor = "crosshair";
  else el.style.cursor = "";
}

function setTool(next) {
  tool = tool === next ? "" : next;
  ["coord", "measure"].forEach(function (id) {
    document.getElementById(id).classList.toggle("active", tool === id);
  });
  if (tool !== "measure") clearPending();
  readout.hidden = tool !== "coord";
  map.dragging.enable();
  applyCursor();
  if (tool === "coord") note("Координата: координаты под курсором, двойной щелчок ставит табличку.");
  else if (tool === "measure") note("Измерение: двойной щелчок — первая точка, ещё один — вторая. Линия и расстояние.");
  else note("Режим выключен. Alt и левая кнопка увеличивают область.");
}

function clearPending() {
  pending = null;
  if (pendingMarker) {
    measureGroup.removeLayer(pendingMarker);
    pendingMarker = null;
  }
}

function addMeasurement(a, b) {
  const id = measureSeq++;
  const item = { id: id, a: { lat: a.lat, lon: a.lon }, b: { lat: b.lat, lon: b.lon } };
  item.line = L.polyline([[a.lat, a.lon], [b.lat, b.lon]], { color: "#ffe14a", weight: 4, opacity: 1 }).addTo(measureGroup);
  item.line.bringToFront();
  item.label = L.marker([(a.lat + b.lat) / 2, (a.lon + b.lon) / 2], {
    interactive: false,
    keyboard: false,
    icon: L.divIcon({ className: "measure-label", html: formatDistance(distanceMeters(a, b)), iconSize: null })
  }).addTo(measureGroup);
  item.handleA = makeHandle(item, "a");
  item.handleB = makeHandle(item, "b");
  measurements.push(item);
}

function redrawMeasurement(item) {
  item.line.setLatLngs([[item.a.lat, item.a.lon], [item.b.lat, item.b.lon]]);
  item.label.setLatLng([(item.a.lat + item.b.lat) / 2, (item.a.lon + item.b.lon) / 2]);
  item.label.setIcon(L.divIcon({
    className: "measure-label",
    html: formatDistance(distanceMeters(item.a, item.b)),
    iconSize: null
  }));
  item.handleA.setLatLng([item.a.lat, item.a.lon]);
  item.handleB.setLatLng([item.b.lat, item.b.lon]);
}

function makeHandle(item, key) {
  const point = item[key];
  const marker = L.marker([point.lat, point.lon], {
    draggable: true,
    keyboard: false,
    icon: L.divIcon({ className: "measure-handle", iconSize: [12, 12], iconAnchor: [6, 6] })
  }).addTo(measureGroup);
  marker.on("drag", function () {
    const latlng = marker.getLatLng();
    item[key].lat = latlng.lat;
    item[key].lon = latlng.lng;
    redrawMeasurement(item);
  });
  return marker;
}

function removeMeasurement(id) {
  measurements = measurements.filter(function (item) {
    if (item.id !== id) return true;
    measureGroup.removeLayer(item.line);
    measureGroup.removeLayer(item.label);
    measureGroup.removeLayer(item.handleA);
    measureGroup.removeLayer(item.handleB);
    return false;
  });
}

function segmentDistance(x, y, ax, ay, bx, by) {
  const dx = bx - ax;
  const dy = by - ay;
  const len = dx * dx + dy * dy;
  let t = len === 0 ? 0 : ((x - ax) * dx + (y - ay) * dy) / len;
  t = Math.max(0, Math.min(1, t));
  const px = ax + t * dx;
  const py = ay + t * dy;
  return Math.hypot(x - px, y - py);
}

function measurementAt(x, y) {
  let best = null;
  let bestD = 14;
  measurements.forEach(function (item) {
    const a = map.latLngToContainerPoint([item.a.lat, item.a.lon]);
    const b = map.latLngToContainerPoint([item.b.lat, item.b.lon]);
    const d = segmentDistance(x, y, a.x, a.y, b.x, b.y);
    if (d <= bestD) {
      bestD = d;
      best = item;
    }
  });
  return best;
}

function pointAt(x, y) {
  let best = null;
  let bestD = Infinity;
  (lastView.tracks || []).forEach(function (track) {
    if (!track.visible) return;
    track.points.forEach(function (point, index) {
      const pt = map.latLngToContainerPoint([point.lat, point.lon]);
      const d = Math.hypot(pt.x - x, pt.y - y);
      const allow = Math.max(8, Number(track.pointRadius || 2) + 6);
      if (d <= allow && d < bestD) {
        bestD = d;
        best = { track: track, index: index, point: point };
      }
    });
  });
  return best;
}

const menuEl = document.getElementById("menu");

function closeMenu() {
  menuEl.hidden = true;
  menuEl.replaceChildren();
}

function menuButton(text, action) {
  const button = document.createElement("button");
  button.type = "button";
  button.textContent = text;
  button.addEventListener("click", function (event) {
    event.stopPropagation();
    closeMenu();
    action();
  });
  menuEl.appendChild(button);
}

function openMenu(event, preset) {
  closeMenu();
  menuEl.hidden = false;
  menuEl.style.left = Math.min(event.clientX, window.innerWidth - 240) + "px";
  menuEl.style.top = Math.min(event.clientY, window.innerHeight - 220) + "px";
  if (preset && preset.freeId) {
    menuButton("Удалить", function () {
      freeCoords = freeCoords.filter(function (plate) { return plate.id !== preset.freeId; });
      layoutLabels();
    });
    return;
  }
  const rect = mapEl.getBoundingClientRect();
  const x = event.clientX - rect.left;
  const y = event.clientY - rect.top;
  if (insideSelection(x, y)) {
    menuButton("Удалить точки", function () { applySelection("deletePointsInBoxes"); });
    menuButton("Вынести в отдельный трек", function () { applySelection("extractPointsInBoxes"); });
    menuButton("Снять выделение", function () {
      selections = [];
      placeSelections();
      note("Выделение снято");
    });
    return;
  }
  const measured = measurementAt(x, y);
  if (measured) {
    menuButton("Удалить отрезок", function () { removeMeasurement(measured.id); });
    return;
  }
  const hit = pointAt(x, y);
  if (hit) {
    menuButton("Zoom", function () {
      map.setView([hit.point.lat, hit.point.lon], basemap().maxNativeZoom);
    });
    menuButton(hit.point.showCoords ? "Скрыть координаты" : "Показать координаты", function () {
      call("togglePointCoords", [hit.track.id, hit.index]).then(function (view) { show(view, false); }).catch(fail);
    });
    menuButton("Настроить трек", function () {
      selected = hit.track.id;
      renderList();
      openStyle(hit.track.id);
    });
    menuButton("Удалить точку", function () {
      call("deletePoint", [hit.track.id, hit.index]).then(function (view) { show(view, false); }).catch(fail);
    });
    const rule = document.createElement("hr");
    menuEl.appendChild(rule);
  }
  menuButton(lastView.showComments ? "Скрыть высоты" : "Показать высоты", function () {
    call("toggleComments", []).then(function (view) { show(view, false); }).catch(fail);
  });
  menuButton("Сохранить скриншот карты", saveMap);
}

function saveMap() {
  const mapRect = mapEl.getBoundingClientRect();
  const viewRect = map.getContainer().getBoundingClientRect();
  const left = Math.max(mapRect.left, viewRect.left);
  const top = Math.max(mapRect.top, viewRect.top);
  const right = Math.min(mapRect.right, viewRect.right);
  const bottom = Math.min(mapRect.bottom, viewRect.bottom);
  call("saveScreenshot", [left, top, Math.max(1, right - left), Math.max(1, bottom - top)])
    .then(function (view) { show(view, false); })
    .catch(fail);
}

function openProfile() {
  if (!selectedTrack()) return fail(new Error("Сначала выберите трек справа"));
  note("Строится разрез…");
  call("showTrackProfile", [selected]).then(function (data) {
    if (!data || !data.ok) return fail(new Error((data && data.error) || "Разрез не построен"));
    note("Строится разрез «" + data.name + "»… Окно откроется, когда высоты будут готовы.");
  }).catch(fail);
}

function openStyle(id) {
  const track = (lastView.tracks || []).find(function (item) { return item.id === id; });
  if (!track) {
    fail(new Error("Сначала выберите трек в списке"));
    return;
  }
  const dialog = document.getElementById("styledlg");
  const form = document.getElementById("styleform");
  document.getElementById("styletitle").textContent = "Настройка трека: " + track.name;
  form.lineColor.value = track.lineColor;
  form.lineWidth.value = track.lineWidth;
  form.pointColor.value = track.pointColor;
  form.pointRadius.value = track.pointRadius;
  form.lineOpacity.value = track.lineOpacity;
  form.pointOpacity.value = track.pointOpacity;
  form.fontSize.value = track.fontSize;
  form.showLine.checked = track.showLine !== false;
  dialog.hidden = false;
  form.onsubmit = function (event) {
    event.preventDefault();
    call("setStyle", [
      track.id,
      form.lineColor.value,
      Number(form.lineWidth.value),
      form.pointColor.value,
      Number(form.pointRadius.value),
      Number(form.lineOpacity.value),
      Number(form.pointOpacity.value),
      Number(form.fontSize.value),
      form.showLine.checked
    ]).then(function (view) {
      dialog.hidden = true;
      show(view, false);
    }).catch(fail);
  };
}

document.getElementById("stylecancel").addEventListener("click", function () {
  document.getElementById("styledlg").hidden = true;
});

document.getElementById("open").addEventListener("click", function () {
  call("openXLSX", [true]).then(function (view) { show(view, true); }).catch(fail);
});
document.getElementById("add").addEventListener("click", function () {
  call("openXLSX", [false]).then(function (view) { show(view, true); }).catch(fail);
});
document.getElementById("save").addEventListener("click", function () {
  if (!selected) return fail(new Error("Сначала выберите трек в списке"));
  call("saveTrack", [selected]).then(function (view) { show(view, false); }).catch(fail);
});
document.getElementById("del").addEventListener("click", function () {
  if (!selected) return;
  call("deleteTrack", [selected]).then(function (view) { show(view, false); }).catch(fail);
});
document.getElementById("clear").addEventListener("click", function () {
  call("clearTracks", []).then(function (view) { show(view, false); }).catch(fail);
});
document.getElementById("style").addEventListener("click", function () {
  if (!selectedTrack()) return fail(new Error("Сначала выберите трек в списке"));
  openStyle(selected);
});
document.getElementById("coord").addEventListener("click", function () { setTool("coord"); });
document.getElementById("measure").addEventListener("click", function () { setTool("measure"); });
document.getElementById("help").addEventListener("click", function () {
  call("openHelp", []).then(function (message) { if (message) fail(new Error(message)); else note("Справка открыта в браузере"); }).catch(fail);
});

let offlinePath = "";
let demPath = "";
const settingsDialog = document.getElementById("settingsdlg");
document.getElementById("settings").addEventListener("click", function () {
  fillSettings(lastView);
  settingsDialog.hidden = false;
});
document.getElementById("settingsform").addEventListener("submit", function (event) { event.preventDefault(); });
function fillSettings(view) {
  if (!view) return;
  if (view.basemap && BASEMAPS.some(function (item) { return item.id === view.basemap; })) {
    basemapSelect.value = view.basemap;
  }
  offlinePath = view.offlineDir || "";
  demPath = view.demDir || "";
  document.getElementById("offlinepath").textContent = offlinePath || "Папка не выбрана";
  document.getElementById("dempath").textContent = demPath || "Папка не выбрана";
  document.getElementById("offlinescheme2").value = view.offlineScheme || "zxy";
  document.getElementById("onlinerelief").value = view.onlineRelief || "";
}
document.getElementById("offlinepick").addEventListener("click", function () {
  call("pickTileFolder", []).then(function (path) {
    if (!path) return;
    return call("scanTileFolder", [path]).then(function (scan) { return { path: path, scan: scan }; });
  }).then(function (found) {
    if (!found) return;
    if (!found.scan || !found.scan.ok) return fail(new Error((found.scan && found.scan.message) || "Тайлы не найдены"));
    offlinePath = found.scan.path || found.path;
    document.getElementById("offlinepath").textContent = offlinePath;
    note(found.scan.message || "Папка карты выбрана");
  }).catch(fail);
});
document.getElementById("dem").addEventListener("click", function () {
  call("pickDemFolder", []).then(function (path) {
    if (!path) return;
    demPath = path;
    document.getElementById("dempath").textContent = path;
  }).catch(fail);
});
document.getElementById("settingsapply").addEventListener("click", function () {
  const payload = {
    basemap: basemapSelect.value,
    offlinePath: offlinePath,
    offlineScheme: document.getElementById("offlinescheme2").value,
    onlineRelief: document.getElementById("onlinerelief").value,
    demPath: demPath
  };
  call("applySettings", [JSON.stringify(payload)]).then(function (view) {
    if (!view) return;
    show(view, false);
    if (view.error) return;
    applyBasemap(basemapSelect.value);
    if (view.offlineURL) addOfflineLayer({ url: view.offlineURL, maxZoom: view.offlineMax || 18, name: view.offlineName || "Автономная" });
    else removeOfflineLayer();
    settingsDialog.hidden = true;
  }).catch(fail);
});
document.getElementById("profile").addEventListener("click", openProfile);

function addOfflineLayer(spec) {
  removeOfflineLayer();
  const layer = tileLayer(spec.url, { maxNativeZoom: spec.maxZoom, attribution: "Локальные тайлы" });
  layer.__offline = true;
  layer.addTo(baseGroup);
  const option = document.createElement("option");
  option.value = "offline";
  option.textContent = spec.name;
  option.dataset.offline = "1";
  basemapSelect.appendChild(option);
  basemapSelect.value = "offline";
}

function removeOfflineLayer() {
  baseGroup.eachLayer(function (layer) { if (layer.__offline) baseGroup.removeLayer(layer); });
  Array.from(basemapSelect.options).forEach(function (option) {
    if (option.dataset.offline) option.remove();
  });
  if (basemapSelect.value === "offline") {
    basemapSelect.value = basemapId;
    applyBasemap(basemapId);
  }
}

document.getElementById("list").addEventListener("contextmenu", function (event) {
  event.preventDefault();
  const row = event.target.closest ? event.target.closest("li") : null;
  closeMenu();
  menuEl.hidden = false;
  menuEl.style.left = Math.min(event.clientX, window.innerWidth - 240) + "px";
  menuEl.style.top = Math.min(event.clientY, window.innerHeight - 140) + "px";
  if (!row) {
    menuButton("Вставить координаты", pasteFromClipboard);
    return;
  }
  const id = Number(row.dataset.id);
  if (!picked.has(id)) {
    picked = new Set([id]);
    selected = id;
    renderList();
  }
  const ids = (lastView.tracks || []).map(function (track) { return track.id; }).filter(function (item) { return picked.has(item); });
  menuButton("Сохранить трек", function () {
    selected = id;
    call("saveTrack", [id]).then(function (view) { show(view, false); }).catch(fail);
  });
  if (ids.length >= 2) {
    menuButton("Объединить треки", function () {
      call("mergeTracks", [ids]).then(function (view) {
        picked = new Set(view.select ? [view.select] : []);
        show(view, false);
      }).catch(fail);
    });
  }
  menuButton(ids.length > 1 ? "Удалить треки" : "Удалить трек", function () {
    call("deleteTracks", [ids]).then(function (view) {
      picked = new Set();
      show(view, false);
    }).catch(fail);
  });
});
document.getElementById("side").addEventListener("contextmenu", function (event) {
  if (event.target.closest && event.target.closest("#list")) return;
  event.preventDefault();
  closeMenu();
  menuEl.hidden = false;
  menuEl.style.left = Math.min(event.clientX, window.innerWidth - 240) + "px";
  menuEl.style.top = Math.min(event.clientY, window.innerHeight - 80) + "px";
  menuButton("Вставить координаты", pasteFromClipboard);
});

document.getElementById("fit").addEventListener("click", function () {
  if (!visiblePoints().length) return note("Нет видимых точек");
  const bounds = L.latLngBounds(visiblePoints().map(function (point) { return [point.lat, point.lon]; }));
  map.fitBounds(bounds, { padding: [28, 28], maxZoom: 14 });
});

function pasteFromClipboard() {
  const send = function (text) {
    call("pasteText", [text || ""]).then(function (view) { show(view, true); }).catch(fail);
  };
  if (navigator.clipboard && navigator.clipboard.readText) {
    navigator.clipboard.readText().then(send).catch(function () { send(""); });
    return;
  }
  send("");
}

map.on("mousedown", function (event) {
  const native = event.originalEvent;
  if (!native || native.button !== 0) return;
  if (native.altKey) {
    L.DomEvent.stop(native);
    map.dragging.disable();
    const point = event.containerPoint;
    zoomDrag = { x: point.x, y: point.y };
    zoomRect.hidden = false;
    zoomRect.style.left = point.x + "px";
    zoomRect.style.top = point.y + "px";
    zoomRect.style.width = "0px";
    zoomRect.style.height = "0px";
    return;
  }
  if (!native.ctrlKey) return;
  L.DomEvent.stop(native);
  map.dragging.disable();
  const point = event.containerPoint;
  selectDrag = { x: point.x, y: point.y, invert: !!native.shiftKey, box: document.createElement("div") };
  selectLayer.appendChild(selectDrag.box);
  selectDrag.box.style.left = point.x + "px";
  selectDrag.box.style.top = point.y + "px";
});

map.on("mousemove", function (event) {
  if (tool !== "coord") return;
  readout.hidden = false;
  readout.textContent = event.latlng.lat.toFixed(6) + ", " + event.latlng.lng.toFixed(6);
  const point = map.latLngToContainerPoint(event.latlng);
  readout.style.left = (point.x + 16) + "px";
  readout.style.top = (point.y + 16) + "px";
});

map.on("dblclick", function (event) {
  if (tool === "coord") {
    freeCoords.push({
      id: freeSeq++,
      lat: event.latlng.lat,
      lon: event.latlng.lng,
      ox: 14,
      oy: -18
    });
    layoutLabels();
    note("Табличка координат поставлена");
    return;
  }
  if (tool !== "measure") return;
  const here = { lat: event.latlng.lat, lon: event.latlng.lng };
  if (!pending) {
    pending = here;
    pendingMarker = L.marker([here.lat, here.lon], {
      interactive: false,
      keyboard: false,
      icon: L.divIcon({ className: "measure-handle", iconSize: [12, 12], iconAnchor: [6, 6] })
    }).addTo(measureGroup);
    note("Первая точка измерения. Двойной щелчок ставит вторую.");
    return;
  }
  addMeasurement(pending, here);
  clearPending();
  note("Отрезок: " + formatDistance(distanceMeters(measurements[measurements.length - 1].a, measurements[measurements.length - 1].b)));
});

mapEl.addEventListener("contextmenu", function (event) {
  if (event.target.closest && event.target.closest(".tag")) return;
  event.preventDefault();
  openMenu(event);
});

function overlapsBox(a, b) {
  return a.south < b.north && a.north > b.south && a.west < b.east && a.east > b.west;
}

function subtractBox(source, cut) {
  if (!overlapsBox(source, cut)) return [source];
  const west = Math.max(source.west, cut.west);
  const east = Math.min(source.east, cut.east);
  const south = Math.max(source.south, cut.south);
  const north = Math.min(source.north, cut.north);
  const parts = [];
  if (source.south < south) parts.push({ south: source.south, north: south, west: source.west, east: source.east });
  if (north < source.north) parts.push({ south: north, north: source.north, west: source.west, east: source.east });
  if (source.west < west) parts.push({ south: south, north: north, west: source.west, east: west });
  if (east < source.east) parts.push({ south: south, north: north, west: east, east: source.east });
  return parts.filter(function (part) { return part.north - part.south > 1e-9 && part.east - part.west > 1e-9; });
}

function xorBoxes(boxes, added) {
  let uncovered = [added];
  const next = [];
  boxes.forEach(function (box) {
    subtractBox(box, added).forEach(function (part) { next.push(part); });
    uncovered = uncovered.reduce(function (list, piece) { return list.concat(subtractBox(piece, box)); }, []);
  });
  return next.concat(uncovered);
}

function insideSelection(x, y) {
  const ll = map.containerPointToLatLng([x, y]);
  return selections.some(function (box) {
    return ll.lat >= box.south && ll.lat <= box.north && ll.lng >= box.west && ll.lng <= box.east;
  });
}

function placeSelections() {
  selectLayer.replaceChildren();
  selections.forEach(function (box) {
    const a = map.latLngToContainerPoint([box.north, box.west]);
    const b = map.latLngToContainerPoint([box.south, box.east]);
    const node = document.createElement("div");
    node.style.left = Math.min(a.x, b.x) + "px";
    node.style.top = Math.min(a.y, b.y) + "px";
    node.style.width = Math.abs(b.x - a.x) + "px";
    node.style.height = Math.abs(b.y - a.y) + "px";
    selectLayer.appendChild(node);
  });
}

function applySelection(method) {
  if (!selected || !selections.length) return fail(new Error("Сначала выберите трек справа и обведите область с Ctrl"));
  call(method, [selected, selections]).then(function (view) {
    selections = [];
    placeSelections();
    show(view, false);
  }).catch(fail);
}

window.addEventListener("mousemove", function (event) {
  if (listDrag) {
    if (Math.abs(event.clientY - listDrag.y) > 4) listDrag.moved = true;
    if (!listDrag.moved) return;
    suppressClick = true;
    clearDropMarks();
    const row = document.querySelector('#list li[data-id="' + listDrag.id + '"]');
    if (row) row.classList.add("dragging");
    const under = document.elementFromPoint(event.clientX, event.clientY);
    const target = under && under.closest ? under.closest("#list li") : null;
    if (target && Number(target.dataset.id) !== listDrag.id) {
      const rect = target.getBoundingClientRect();
      target.classList.add(event.clientY < rect.top + rect.height / 2 ? "drop-before" : "drop-after");
      listDrag.target = Number(target.dataset.id);
      listDrag.after = event.clientY >= rect.top + rect.height / 2;
    } else {
      listDrag.target = 0;
    }
    return;
  }
  if (drag) {
    drag.item.ox = drag.ox + (event.clientX - drag.x);
    drag.item.oy = drag.oy + (event.clientY - drag.y);
    if (drag.item.kind === "comment") {
      drag.item.point = null;
      const track = (lastView.tracks || []).find(function (item) { return item.id === drag.item.trackId; });
      if (track) {
        track.points[drag.item.index].commentX = drag.item.ox;
        track.points[drag.item.index].commentY = drag.item.oy;
      }
    } else if (drag.item.kind === "coord") {
      const track = (lastView.tracks || []).find(function (item) { return item.id === drag.item.trackId; });
      if (track) {
        track.points[drag.item.index].coordX = drag.item.ox;
        track.points[drag.item.index].coordY = drag.item.oy;
      }
    } else if (drag.item.plate) {
      drag.item.plate.ox = drag.item.ox;
      drag.item.plate.oy = drag.item.oy;
    }
    layoutLabels();
    return;
  }
  if (selectDrag) {
    const point = map.mouseEventToContainerPoint(event);
    selectDrag.box.style.left = Math.min(selectDrag.x, point.x) + "px";
    selectDrag.box.style.top = Math.min(selectDrag.y, point.y) + "px";
    selectDrag.box.style.width = Math.abs(point.x - selectDrag.x) + "px";
    selectDrag.box.style.height = Math.abs(point.y - selectDrag.y) + "px";
    return;
  }
  if (!zoomDrag) return;
  const point = map.mouseEventToContainerPoint(event);
  zoomRect.style.left = Math.min(zoomDrag.x, point.x) + "px";
  zoomRect.style.top = Math.min(zoomDrag.y, point.y) + "px";
  zoomRect.style.width = Math.abs(point.x - zoomDrag.x) + "px";
  zoomRect.style.height = Math.abs(point.y - zoomDrag.y) + "px";
});

window.addEventListener("mouseup", function (event) {
  if (listDrag && event.button === 0) {
    const dragInfo = listDrag;
    listDrag = null;
    clearDropMarks();
    if (dragInfo.moved && dragInfo.target) {
      const ids = (lastView.tracks || []).map(function (track) { return track.id; });
      const from = ids.indexOf(dragInfo.id);
      if (from >= 0) ids.splice(from, 1);
      let to = ids.indexOf(dragInfo.target);
      if (to < 0) to = ids.length;
      else if (dragInfo.after) to += 1;
      ids.splice(to, 0, dragInfo.id);
      call("reorderTracks", [ids]).then(function (view) { show(view, false); }).catch(fail);
    }
    return;
  }
  if (drag && event.button === 0) {
    const item = drag.item;
    drag = null;
    if (item.kind === "comment" || item.kind === "coord") {
      call("updateOffset", [item.trackId, item.index, item.kind === "coord" ? "coord" : "comment", item.ox, item.oy]).catch(fail);
    }
  }
  if (selectDrag && event.button === 0) {
    map.dragging.enable();
    const point = map.mouseEventToContainerPoint(event);
    const x = point.x;
    const y = point.y;
    const w = Math.abs(x - selectDrag.x);
    const h = Math.abs(y - selectDrag.y);
    const left = Math.min(selectDrag.x, x);
    const top = Math.min(selectDrag.y, y);
    const invert = selectDrag.invert;
    selectDrag = null;
    if (w < 8 || h < 8) {
      placeSelections();
      return;
    }
    const a = map.containerPointToLatLng([left, top]);
    const b = map.containerPointToLatLng([left + w, top + h]);
    const box = {
      south: Math.min(a.lat, b.lat),
      north: Math.max(a.lat, b.lat),
      west: Math.min(a.lng, b.lng),
      east: Math.max(a.lng, b.lng)
    };
    selections = invert ? xorBoxes(selections, box) : selections.concat([box]);
    placeSelections();
    const track = selectedTrack();
    note("Областей: " + selections.length + ". Действие относится к активному треку «" + (track ? track.name : "не выбран") + "». Ctrl добавляет, Ctrl+Shift инвертирует наложение. Правый щелчок — меню, Esc снимает.");
    return;
  }
  if (!zoomDrag || event.button !== 0) return;
  map.dragging.enable();
  const point = map.mouseEventToContainerPoint(event);
  const x = point.x;
  const y = point.y;
  const w = Math.abs(x - zoomDrag.x);
  const h = Math.abs(y - zoomDrag.y);
  const left = Math.min(zoomDrag.x, x);
  const top = Math.min(zoomDrag.y, y);
  zoomDrag = null;
  zoomRect.hidden = true;
  if (w < 8 || h < 8) return;
  const a = map.containerPointToLatLng([left, top]);
  const b = map.containerPointToLatLng([left + w, top + h]);
  map.fitBounds(L.latLngBounds(a, b));
});

document.addEventListener("mousedown", function (event) {
  if (!menuEl.hidden && !menuEl.contains(event.target)) closeMenu();
});

map.on("move zoom resize", function () {
  layoutLabels();
  placeSelections();
});
window.addEventListener("keydown", function (event) {
  if (event.key === "Control" || event.key === "Alt") {
    if (event.key === "Control") ctrlHeld = true;
    if (event.key === "Alt") altHeld = true;
    applyCursor();
    return;
  }
  if (event.key !== "Escape" || !selections.length) return;
  selections = [];
  selectDrag = null;
  placeSelections();
  note("Выделение снято");
});
window.addEventListener("keyup", function (event) {
  if (event.key === "Control") ctrlHeld = false;
  if (event.key === "Alt") altHeld = false;
  if (event.key === "Control" || event.key === "Alt") applyCursor();
});
window.addEventListener("blur", function () {
  ctrlHeld = false;
  altHeld = false;
  applyCursor();
});
window.addEventListener("resize", function () {
  map.invalidateSize();
  layoutLabels();
});

call("state", []).then(function (view) {
  show(view, !!(view && view.fit));
  fillSettings(view);
  if (view && view.basemap && BASEMAPS.some(function (item) { return item.id === view.basemap; })) applyBasemap(view.basemap);
  if (view && view.offlineURL) addOfflineLayer({ url: view.offlineURL, maxZoom: view.offlineMax || 18, name: view.offlineName || "Автономная" });
  setTimeout(function () { map.invalidateSize(); if (view && view.fit) show(view, true); }, 200);
}).catch(fail);
