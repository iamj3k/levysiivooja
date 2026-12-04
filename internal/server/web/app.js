(() => {
  'use strict';

  // Category metadata & colors (WinDirStat-inspired high-contrast palette)
  const CATEGORIES = {
    game:       { label: 'Pelitiedostot',      color: '#e11d48' },
    video:      { label: 'Videot',             color: '#9333ea' },
    disk_image: { label: 'Virtuaalilevyt/ISO', color: '#f97316' },
    archive:    { label: 'Arkistot',           color: '#eab308' },
    binary:     { label: 'Ohjelmat/DLL',       color: '#2563eb' },
    audio:      { label: 'Ääni',               color: '#06b6d4' },
    image:      { label: 'Kuvat',              color: '#10b981' },
    document:   { label: 'Dokumentit',         color: '#14b8a6' },
    code:       { label: 'Koodi',              color: '#6366f1' },
    cache:      { label: 'Välimuisti/Temp',    color: '#d97706' },
    other:      { label: 'Muut',               color: '#64748b' },
    dir:        { label: 'Kansio',             color: '#3b82f6' },
  };

  const VIEW_TITLES = {
    overview:  'Yleiskatsaus',
    treemap:   'Levykartta (WinDirStat)',
    launchers: 'Pelilauncherit & Piilotetut tilasyöpöt',
    apps:      'Asennetut sovellukset',
    files:     'Suurimmat tiedostot',
  };

  // Application state
  const state = {
    activeView: 'overview',
    drives: [],
    scanSummary: null,
    currentTreemapPath: '',
    treemapRoot: null,
    treemapRects: [],
    hoveredRect: null,
    selectedNode: null,
    treeNode: null,
    treeChildren: [],
    launchersData: null,
    activeLauncherFilter: 'all',
    appsData: [],
    appsLoaded: false,
    largestFiles: [],
    pendingDelete: null,
  };

  const $ = (id) => document.getElementById(id);

  // Formatters
  function formatBytes(bytes) {
    if (bytes == null || isNaN(bytes) || bytes <= 0) return '0 B';
    const units = ['B', 'Kt', 'Mt', 'Gt', 'Tt'];
    let val = Number(bytes);
    let idx = 0;
    while (val >= 1024 && idx < units.length - 1) {
      val /= 1024;
      idx++;
    }
    return (idx === 0 ? val.toFixed(0) : val >= 100 ? val.toFixed(0) : val.toFixed(1)) + ' ' + units[idx];
  }

  function formatNumber(n) {
    return Number(n || 0).toLocaleString('fi-FI');
  }

  function escHtml(str) {
    return String(str || '')
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  // Toast helper
  function toast(message, isError = false) {
    const el = document.createElement('div');
    el.className = 'toast ' + (isError ? 'toast-err' : 'toast-ok');
    el.textContent = message;
    $('toastContainer').appendChild(el);
    setTimeout(() => {
      el.style.opacity = '0';
      el.style.transition = 'opacity 0.25s';
      setTimeout(() => el.remove(), 260);
    }, 3400);
  }

  // API helpers
  async function apiGet(url) {
    const res = await fetch(url);
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || 'Pyyntö epäonnistui');
    return data;
  }

  async function apiPost(url, body = {}) {
    const res = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || 'Toiminto epäonnistui');
    return data;
  }

  // Navigation
  function switchView(viewName) {
    state.activeView = viewName;
    document.querySelectorAll('.nav-item').forEach((btn) => {
      btn.classList.toggle('active', btn.dataset.view === viewName);
    });
    document.querySelectorAll('.view').forEach((sec) => {
      sec.classList.toggle('active', sec.id === 'view-' + viewName);
    });
    $('viewTitle').textContent = VIEW_TITLES[viewName] || 'Levysiivooja';

    if (viewName === 'treemap') {
      requestAnimationFrame(() => {
        resizeCanvas();
        drawTreemap();
      });
    } else if (viewName === 'apps' && !state.appsLoaded) {
      loadApps(false);
    } else if (viewName === 'launchers' && !state.launchersData) {
      loadLaunchers(false);
    } else if (viewName === 'files') {
      loadLargestFiles();
    }
  }

  // Drives
  async function loadDrives() {
    try {
      const drives = await apiGet('/api/drives');
      state.drives = drives || [];
      renderDrives();
      if (!$('customScanPath').value && state.drives.length > 0) {
        $('customScanPath').value = state.drives[0].path;
      }
    } catch (err) {
      toast('Asemien luku epäonnistui: ' + err.message, true);
    }
  }

  function renderDrives() {
    const grid = $('drivesGrid');
    if (!state.drives.length) {
      grid.innerHTML = '<div class="empty-inline">Asemia ei löytynyt.</div>';
      return;
    }
    grid.innerHTML = state.drives.map((d) => {
      const pct = Math.min(100, Math.max(0, d.usedPercent || 0));
      let barColor = '#3b82f6';
      if (pct >= 88) barColor = '#ef4444';
      else if (pct >= 75) barColor = '#f59e0b';

      return `
        <div class="drive-card">
          <div class="drive-head">
            <div>
              <div class="drive-letter">${escHtml(d.path)} <span class="drive-label">(${escHtml(d.label)})</span></div>
              <div class="drive-label">${escHtml(d.driveType)}</div>
            </div>
            <button class="btn btn-primary btn-sm" data-scan-drive="${escHtml(d.path)}">Skannaa levy</button>
          </div>
          <div class="drive-bar-track">
            <div class="drive-bar-fill" style="width:${pct.toFixed(1)}%;background:${barColor}"></div>
          </div>
          <div class="drive-stats">
            <span>Käytetty: <strong>${formatBytes(d.usedBytes)}</strong> (${pct.toFixed(0)}%)</span>
            <span>Vapaana: <strong>${formatBytes(d.freeBytes)}</strong> / ${formatBytes(d.totalBytes)}</span>
          </div>
        </div>
      `;
    }).join('');

    grid.querySelectorAll('[data-scan-drive]').forEach((btn) => {
      btn.addEventListener('click', () => startScan(btn.dataset.scanDrive));
    });
  }

  // Disk Scan Control
  async function startScan(targetPath) {
    if (!targetPath || !targetPath.trim()) {
      toast('Syötä skannattava polku (esim. C:\\)', true);
      return;
    }
    try {
      await apiPost('/api/scan', { path: targetPath.trim() });
      $('customScanPath').value = targetPath.trim();
      toast('Skannaus aloitettu: ' + targetPath.trim());
    } catch (err) {
      toast('Skannauksen käynnistys epäonnistui: ' + err.message, true);
    }
  }

  async function cancelScan() {
    try {
      await apiPost('/api/scan/cancel');
      toast('Skannaus peruutettu');
    } catch (err) {
      toast(err.message, true);
    }
  }

  function handleProgress(p) {
    const scanning = Boolean(p.scanning);
    $('scanBanner').hidden = !scanning;
    $('sidebarScanBox').hidden = !scanning;

    if (scanning) {
      const secs = ((p.elapsedMs || 0) / 1000).toFixed(1);
      const statStr = `${formatBytes(p.bytesScanned)} · ${formatNumber(p.filesScanned)} tiedostoa · ${secs} s`;
      $('scanBannerTitle').textContent = `Skannataan ${p.rootPath || ''}…`;
      $('scanBannerPath').textContent = p.currentPath ? ' — ' + p.currentPath : '';
      $('scanBannerStats').textContent = statStr;
      $('sidebarScanStats').textContent = statStr;
      $('sidebarScanPath').textContent = p.currentPath || '';
    } else if (p.error) {
      toast('Skannausvirhe: ' + p.error, true);
    } else if (p.done) {
      refreshAfterScan();
    }
  }

  async function refreshAfterScan() {
    try {
      const status = await apiGet('/api/scan/status');
      if (status.summary && status.summary.rootPath) {
        state.scanSummary = status.summary;
        $('badgeTreemap').textContent = formatBytes(status.summary.totalBytes);
        $('badgeFiles').textContent = formatNumber(status.summary.fileCount);
        renderCategoryBreakdown(status.summary);
        await loadTreemapAndTree('');
        await loadLargestFiles();
      }
    } catch (err) {
      console.error(err);
    }
  }

  function renderCategoryBreakdown(summary) {
    const el = $('categoryBreakdown');
    $('overviewScanMeta').textContent = `${summary.rootPath} · ${formatBytes(summary.totalBytes)} (${formatNumber(summary.fileCount)} tiedostoa, ${(summary.elapsedMs / 1000).toFixed(1)} s)`;
    if (!summary.categories || !summary.categories.length) {
      el.innerHTML = '<div class="empty-inline">Ei tiedostoja.</div>';
      return;
    }
    const total = summary.totalBytes || 1;
    el.innerHTML = summary.categories.slice(0, 7).map((c) => {
      const meta = CATEGORIES[c.category] || CATEGORIES.other;
      const pct = Math.min(100, (c.bytes / total) * 100);
      return `
        <div class="cat-row">
          <div class="cat-row-top">
            <span><span class="legend-dot" style="display:inline-block;background:${meta.color};margin-right:6px"></span>${meta.label}</span>
            <span class="mono"><strong>${formatBytes(c.bytes)}</strong> <span class="muted">(${pct.toFixed(1)}%)</span></span>
          </div>
          <div class="cat-row-track">
            <div class="cat-row-fill" style="width:${pct.toFixed(1)}%;background:${meta.color}"></div>
          </div>
        </div>
      `;
    }).join('');
  }

  // ==================== TREEMAP (SQUARIFIED) + FOLDER TREE ====================

  function buildLegend() {
    const keys = ['game', 'video', 'disk_image', 'archive', 'binary', 'cache', 'audio', 'image', 'document', 'other'];
    $('treemapLegend').innerHTML = keys.map((k) => {
      const m = CATEGORIES[k];
      return `<span class="legend-item"><span class="legend-dot" style="background:${m.color}"></span>${m.label}</span>`;
    }).join('');
  }

  async function loadTreemapAndTree(dirPath) {
    state.currentTreemapPath = dirPath || '';
    state.selectedNode = null;
    updateSelectedBar();
    const depth = $('treemapDepth').value || '3';
    try {
      const [tmRes, treeRes] = await Promise.all([
        apiGet(`/api/treemap?path=${encodeURIComponent(state.currentTreemapPath)}&depth=${depth}`),
        apiGet(`/api/tree?path=${encodeURIComponent(state.currentTreemapPath)}&limit=250`),
      ]);
      state.treemapRoot = tmRes.node;
      state.treeNode = treeRes.node;
      state.treeChildren = treeRes.children || [];

      renderBreadcrumbs();
      renderTreeTable();
      $('treemapEmpty').style.display = state.treemapRoot ? 'none' : 'flex';
      resizeCanvas();
      drawTreemap();
    } catch (err) {
      toast('Levykartan lataus epäonnistui: ' + err.message, true);
    }
  }

  function renderBreadcrumbs() {
    const el = $('treemapBreadcrumbs');
    const upBtn = $('btnTreemapUp');
    if (!state.treemapRoot) {
      el.innerHTML = '<span class="muted">Skannaa asema nähdäksesi WinDirStat-tyylisen levykartan</span>';
      upBtn.disabled = true;
      return;
    }

    const rootScanPath = state.scanSummary ? state.scanSummary.rootPath : state.treemapRoot.path;
    const curPath = state.treemapRoot.path;
    upBtn.disabled = !state.treemapRoot.parentPath;

    // Build clickable segments from scan root to current path
    const sep = curPath.includes('\\') ? '\\' : '/';
    const crumbs = [];
    if (curPath === rootScanPath) {
      crumbs.push({ label: rootScanPath, path: rootScanPath });
    } else {
      crumbs.push({ label: rootScanPath, path: rootScanPath });
      let rel = curPath;
      if (curPath.toLowerCase().startsWith(rootScanPath.toLowerCase())) {
        rel = curPath.slice(rootScanPath.length).replace(/^[\\/]+/, '');
      }
      const parts = rel.split(/[\\/]+/).filter(Boolean);
      let acc = rootScanPath.replace(/[\\/]+$/, '');
      if (sep === '/' && acc === '') acc = '';
      for (const part of parts) {
        acc = acc ? acc + sep + part : sep + part;
        crumbs.push({ label: part, path: acc });
      }
    }

    el.innerHTML = crumbs.map((c, idx) => {
      const btn = `<button class="crumb-btn" data-crumb="${escHtml(c.path)}">${escHtml(c.label)}</button>`;
      return idx < crumbs.length - 1 ? btn + '<span class="crumb-sep">/</span>' : btn;
    }).join('') + ` <span class="muted mono" style="margin-left:8px">${formatBytes(state.treemapRoot.size)}</span>`;

    el.querySelectorAll('[data-crumb]').forEach((b) => {
      b.addEventListener('click', () => loadTreemapAndTree(b.dataset.crumb));
    });
  }

  function renderTreeTable() {
    const tbody = $('treeTableBody');
    if (!state.treeNode || !state.treeChildren.length) {
      tbody.innerHTML = '<tr><td colspan="5" class="empty-cell">Kansiossa ei ole näytettäviä kohteita.</td></tr>';
      $('treeTableMeta').textContent = '';
      return;
    }

    $('treeTableTitle').textContent = `Sisältö: ${state.treeNode.path}`;
    $('treeTableMeta').textContent = `${formatBytes(state.treeNode.size)} · ${formatNumber(state.treeNode.fileCount)} tiedostoa`;

    const parentSize = state.treeNode.size || 1;
    tbody.innerHTML = state.treeChildren.map((ch, idx) => {
      const pct = Math.min(100, (ch.size / parentSize) * 100);
      const catColor = ch.isDir ? '#3b82f6' : (CATEGORIES[ch.category]?.color || '#64748b');
      const icon = ch.isDir ? '📁' : '📄';
      const isSelected = state.selectedNode && state.selectedNode.path === ch.path;
      return `
        <tr data-tree-idx="${idx}" class="${isSelected ? 'row-selected' : ''}">
          <td>
            <div class="cell-title ${ch.isDir ? 'clickable' : ''}" data-open-dir="${ch.isDir ? escHtml(ch.path) : ''}">
              <span>${icon}</span>
              <span>${escHtml(ch.name)}</span>
            </div>
          </td>
          <td>
            <div class="pct-cell">
              <div class="pct-bar"><div class="pct-fill" style="width:${pct.toFixed(1)}%;background:${catColor}"></div></div>
              <span class="pct-txt mono">${pct.toFixed(1)}%</span>
            </div>
          </td>
          <td style="text-align:right" class="size-val mono">${formatBytes(ch.size)}</td>
          <td style="text-align:right" class="muted mono">${ch.isDir ? formatNumber(ch.fileCount) : '1'}</td>
          <td>
            <div class="row-actions">
              ${ch.isDir ? `<button class="btn btn-ghost btn-xs" data-zoom-path="${escHtml(ch.path)}">Avaa</button>` : ''}
              <button class="btn btn-ghost btn-xs" data-explorer="${escHtml(ch.path)}">Explorer</button>
              <button class="btn btn-danger btn-xs" data-delete-path="${escHtml(ch.path)}" data-delete-name="${escHtml(ch.name)}" data-delete-size="${ch.size}">Poista</button>
            </div>
          </td>
        </tr>
      `;
    }).join('');

    tbody.querySelectorAll('[data-open-dir]').forEach((el) => {
      if (el.dataset.openDir) {
        el.addEventListener('click', () => loadTreemapAndTree(el.dataset.openDir));
      }
    });
    tbody.querySelectorAll('[data-zoom-path]').forEach((btn) => {
      btn.addEventListener('click', () => loadTreemapAndTree(btn.dataset.zoomPath));
    });
    wireActionButtons(tbody);
  }

  // Canvas Squarified Treemap Renderer
  function resizeCanvas() {
    const stage = $('treemapStage');
    const canvas = $('treemapCanvas');
    if (!stage || !canvas) return;
    const rect = stage.getBoundingClientRect();
    const dpr = window.devicePixelRatio || 1;
    canvas.width = Math.max(1, Math.floor(rect.width * dpr));
    canvas.height = Math.max(1, Math.floor(rect.height * dpr));
  }

  function squarify(items, x, y, w, h) {
    const results = [];
    if (!items.length || w <= 1 || h <= 1) return results;
    const total = items.reduce((acc, it) => acc + Math.max(0, it.size), 0);
    if (total <= 0) return results;

    const areaScale = (w * h) / total;
    const scaled = items
      .filter((it) => it.size > 0)
      .map((it) => ({ node: it, area: it.size * areaScale }));

    let rx = x, ry = y, rw = w, rh = h;
    let idx = 0;

    function worstAspect(row, side) {
      if (!row.length || side <= 0) return Infinity;
      let sum = 0, maxA = 0, minA = Infinity;
      for (const r of row) {
        sum += r.area;
        if (r.area > maxA) maxA = r.area;
        if (r.area < minA) minA = r.area;
      }
      if (minA <= 0 || sum <= 0) return Infinity;
      const s2 = side * side;
      const sum2 = sum * sum;
      return Math.max((s2 * maxA) / sum2, sum2 / (s2 * minA));
    }

    while (idx < scaled.length && rw > 0.5 && rh > 0.5) {
      const horizontal = rw >= rh;
      const side = horizontal ? rh : rw;
      const row = [scaled[idx]];
      let rowSum = scaled[idx].area;
      let bestWorst = worstAspect(row, side);
      idx++;

      while (idx < scaled.length) {
        const candidate = scaled[idx];
        const testRow = row.concat(candidate);
        const wAspect = worstAspect(testRow, side);
        if (wAspect <= bestWorst) {
          row.push(candidate);
          rowSum += candidate.area;
          bestWorst = wAspect;
          idx++;
        } else {
          break;
        }
      }

      const thickness = side > 0 ? rowSum / side : 0;
      let offset = 0;
      for (const item of row) {
        const len = thickness > 0 ? item.area / thickness : 0;
        if (horizontal) {
          results.push({ node: item.node, x: rx, y: ry + offset, w: thickness, h: len });
        } else {
          results.push({ node: item.node, x: rx + offset, y: ry, w: len, h: thickness });
        }
        offset += len;
      }

      if (horizontal) {
        rx += thickness;
        rw -= thickness;
      } else {
        ry += thickness;
        rh -= thickness;
      }
    }
    return results;
  }

  function hexToRgb(hex) {
    const n = parseInt(hex.slice(1), 16);
    return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
  }

  function dominantColor(node) {
    if (!node.isDir) {
      return (CATEGORIES[node.category] || CATEGORIES.other).color;
    }
    if (node.children && node.children.length > 0) {
      return dominantColor(node.children[0]);
    }
    return CATEGORIES.dir.color;
  }

  function drawCushionRect(ctx, x, y, w, h, hexColor, isSelected, isHovered) {
    const [r, g, b] = hexToRgb(hexColor);
    // WinDirStat-inspired cushion gradient
    const grad = ctx.createLinearGradient(x, y, x + w * 0.85, y + h);
    grad.addColorStop(0, `rgb(${Math.min(255, r + 38)}, ${Math.min(255, g + 38)}, ${Math.min(255, b + 38)})`);
    grad.addColorStop(0.55, `rgb(${r}, ${g}, ${b})`);
    grad.addColorStop(1, `rgb(${Math.max(0, r - 48)}, ${Math.max(0, g - 48)}, ${Math.max(0, b - 48)})`);

    ctx.fillStyle = grad;
    ctx.fillRect(x, y, w, h);

    // Subtle dark border
    ctx.strokeStyle = 'rgba(8, 12, 18, 0.72)';
    ctx.lineWidth = 1;
    ctx.strokeRect(x + 0.5, y + 0.5, Math.max(0, w - 1), Math.max(0, h - 1));

    if (isHovered) {
      ctx.fillStyle = 'rgba(255, 255, 255, 0.14)';
      ctx.fillRect(x, y, w, h);
      ctx.strokeStyle = '#ffffff';
      ctx.lineWidth = 2;
      ctx.strokeRect(x + 1, y + 1, Math.max(0, w - 2), Math.max(0, h - 2));
    } else if (isSelected) {
      ctx.strokeStyle = '#22d3ee';
      ctx.lineWidth = 2.5;
      ctx.strokeRect(x + 1.25, y + 1.25, Math.max(0, w - 2.5), Math.max(0, h - 2.5));
    }
  }

  function drawTreemap() {
    const canvas = $('treemapCanvas');
    if (!canvas) return;
    const ctx = canvas.getContext('2d');
    const dpr = window.devicePixelRatio || 1;
    const W = canvas.width / dpr;
    const H = canvas.height / dpr;

    ctx.save();
    ctx.scale(dpr, dpr);
    ctx.clearRect(0, 0, W, H);
    ctx.fillStyle = '#090d13';
    ctx.fillRect(0, 0, W, H);

    state.treemapRects = [];
    if (!state.treemapRoot || !state.treemapRoot.children || !state.treemapRoot.children.length) {
      ctx.restore();
      return;
    }

    const leaves = [];

    function layoutNode(node, x, y, w, h, depth) {
      if (w < 2 || h < 2) return;
      const children = node.children || [];
      if (!node.isDir || children.length === 0 || (w < 26 && h < 26)) {
        const entry = { node, x, y, w, h, depth };
        leaves.push(entry);
        return;
      }

      let innerX = x + 1, innerY = y + 1, innerW = w - 2, innerH = h - 2;
      // Draw subtle container header for larger directories at depth 1
      if (depth === 1 && w > 72 && h > 34) {
        ctx.fillStyle = '#141c2b';
        ctx.fillRect(x, y, w, h);
        ctx.strokeStyle = '#2d3b55';
        ctx.lineWidth = 1;
        ctx.strokeRect(x + 0.5, y + 0.5, w - 1, h - 1);

        ctx.fillStyle = '#cbd5e1';
        ctx.font = '600 11px "Segoe UI", system-ui, sans-serif';
        ctx.save();
        ctx.beginPath();
        ctx.rect(x + 4, y + 2, w - 8, 16);
        ctx.clip();
        ctx.fillText(`${node.name} (${formatBytes(node.size)})`, x + 5, y + 13);
        ctx.restore();

        innerX = x + 2;
        innerY = y + 18;
        innerW = w - 4;
        innerH = h - 20;
      }

      const rects = squarify(children, innerX, innerY, innerW, innerH);
      for (const r of rects) {
        layoutNode(r.node, r.x, r.y, r.w, r.h, depth + 1);
      }
    }

    layoutNode(state.treemapRoot, 2, 2, W - 4, H - 4, 0);
    state.treemapRects = leaves;

    for (const r of leaves) {
      const col = dominantColor(r.node);
      const isHovered = state.hoveredRect && state.hoveredRect.node.path === r.node.path && state.hoveredRect.x === r.x;
      const isSelected = state.selectedNode && state.selectedNode.path === r.node.path;
      drawCushionRect(ctx, r.x, r.y, r.w, r.h, col, isSelected, isHovered);

      // Draw crisp label if rectangle is wide/tall enough
      if (r.w > 54 && r.h > 22) {
        ctx.save();
        ctx.beginPath();
        ctx.rect(r.x + 4, r.y + 3, r.w - 8, r.h - 6);
        ctx.clip();
        ctx.fillStyle = 'rgba(255, 255, 255, 0.95)';
        ctx.shadowColor = 'rgba(0, 0, 0, 0.75)';
        ctx.shadowBlur = 3;
        ctx.font = '600 11.5px "Segoe UI", system-ui, sans-serif';
        ctx.fillText(r.node.name, r.x + 5, r.y + 15);
        if (r.h > 36) {
          ctx.fillStyle = 'rgba(255, 255, 255, 0.82)';
          ctx.font = '500 10.5px "Consolas", monospace';
          ctx.fillText(formatBytes(r.node.size), r.x + 5, r.y + 29);
        }
        ctx.restore();
      }
    }

    ctx.restore();
  }

  function hitTestTreemap(clientX, clientY) {
    const canvas = $('treemapCanvas');
    const rect = canvas.getBoundingClientRect();
    const x = clientX - rect.left;
    const y = clientY - rect.top;
    for (let i = state.treemapRects.length - 1; i >= 0; i--) {
      const r = state.treemapRects[i];
      if (x >= r.x && x <= r.x + r.w && y >= r.y && y <= r.y + r.h) {
        return { item: r, relX: x, relY: y, stageW: rect.width, stageH: rect.height };
      }
    }
    return null;
  }

  function updateSelectedBar() {
    const bar = $('selectedBar');
    if (!state.selectedNode) {
      bar.hidden = true;
      return;
    }
    bar.hidden = false;
    $('selName').textContent = (state.selectedNode.isDir ? '📁 ' : '📄 ') + state.selectedNode.name;
    $('selSize').textContent = formatBytes(state.selectedNode.size);
    $('selPath').textContent = state.selectedNode.path;
    $('btnSelZoom').hidden = !state.selectedNode.isDir;
  }

  function setupTreemapEvents() {
    const canvas = $('treemapCanvas');
    const tooltip = $('treemapTooltip');

    canvas.addEventListener('mousemove', (e) => {
      const hit = hitTestTreemap(e.clientX, e.clientY);
      if (!hit) {
        if (state.hoveredRect) {
          state.hoveredRect = null;
          drawTreemap();
        }
        tooltip.hidden = true;
        return;
      }

      if (!state.hoveredRect || state.hoveredRect.node.path !== hit.item.node.path) {
        state.hoveredRect = hit.item;
        drawTreemap();
      }

      const n = hit.item.node;
      const rootSize = state.treemapRoot ? state.treemapRoot.size || 1 : 1;
      const pct = ((n.size / rootSize) * 100).toFixed(2);
      const catLabel = n.isDir ? 'Kansio' : (CATEGORIES[n.category]?.label || 'Tiedosto');

      tooltip.innerHTML = `
        <div class="tt-name">${escHtml(n.name)}</div>
        <div class="tt-size mono">${formatBytes(n.size)} (${pct}%) · ${catLabel}</div>
        <div class="tt-path mono">${escHtml(n.path)}</div>
        <div class="tt-hint">${n.isDir ? 'Kaksoisklikkaa avataksesi kansion' : 'Klikkaa valitaksesi'}</div>
      `;
      tooltip.hidden = false;

      let left = hit.relX + 14;
      let top = hit.relY + 14;
      const tw = tooltip.offsetWidth || 260;
      const th = tooltip.offsetHeight || 90;
      if (left + tw > hit.stageW - 8) left = Math.max(8, hit.relX - tw - 14);
      if (top + th > hit.stageH - 8) top = Math.max(8, hit.relY - th - 14);
      tooltip.style.left = left + 'px';
      tooltip.style.top = top + 'px';
    });

    canvas.addEventListener('mouseleave', () => {
      state.hoveredRect = null;
      tooltip.hidden = true;
      drawTreemap();
    });

    canvas.addEventListener('click', (e) => {
      const hit = hitTestTreemap(e.clientX, e.clientY);
      if (!hit) return;
      state.selectedNode = hit.item.node;
      updateSelectedBar();
      drawTreemap();
      renderTreeTable();
    });

    canvas.addEventListener('dblclick', (e) => {
      const hit = hitTestTreemap(e.clientX, e.clientY);
      if (!hit) return;
      const n = hit.item.node;
      if (n.isDir && n.path) {
        loadTreemapAndTree(n.path);
      } else if (n.parentPath && n.parentPath !== state.currentTreemapPath) {
        loadTreemapAndTree(n.parentPath);
      }
    });

    $('btnTreemapUp').addEventListener('click', () => {
      if (state.treemapRoot && state.treemapRoot.parentPath) {
        loadTreemapAndTree(state.treemapRoot.parentPath);
      }
    });

    $('treemapDepth').addEventListener('change', () => {
      if (state.treemapRoot) {
        loadTreemapAndTree(state.currentTreemapPath);
      }
    });

    $('btnSelZoom').addEventListener('click', () => {
      if (state.selectedNode && state.selectedNode.isDir) {
        loadTreemapAndTree(state.selectedNode.path);
      }
    });

    $('btnSelOpen').addEventListener('click', () => {
      if (state.selectedNode) openInExplorer(state.selectedNode.path);
    });

    $('btnSelDelete').addEventListener('click', () => {
      if (state.selectedNode) {
        askDelete(state.selectedNode.path, state.selectedNode.name, state.selectedNode.size);
      }
    });

    window.addEventListener('resize', () => {
      if (state.activeView === 'treemap') {
        resizeCanvas();
        drawTreemap();
      }
    });
  }

  // ==================== GAME LAUNCHERS & HIDDEN SPACE HOGS ====================

  async function loadLaunchers(refresh = false) {
    if (refresh) {
      $('launchersTableBody').innerHTML = '<tr><td colspan="5" class="empty-cell">Skannataan launchereita ja piilotettuja kansioita…</td></tr>';
    }
    try {
      const data = await apiGet('/api/launchers' + (refresh ? '?refresh=1' : ''));
      state.launchersData = data;
      $('badgeLaunchers').textContent = formatBytes(data.totalBytes || 0);
      renderLaunchers();
      renderQuickWins();
    } catch (err) {
      toast('Launchereiden skannaus epäonnistui: ' + err.message, true);
    }
  }

  function renderQuickWins() {
    const el = $('quickWinsList');
    if (!state.launchersData || !state.launchersData.items) return;
    const wins = state.launchersData.items
      .filter((it) => it.safeToClean || it.kind === 'orphan' || it.kind === 'vm_disk')
      .slice(0, 6);

    if (!wins.length) {
      el.innerHTML = '<div class="empty-inline">Ei löytynyt suuria latausjäänteitä tai välimuisteja — hyvä tilanne!</div>';
      return;
    }

    el.innerHTML = wins.map((it) => `
      <div class="quick-row">
        <div class="quick-row-main">
          <div class="quick-row-title">${escHtml(it.name)}</div>
          <div class="quick-row-sub">${escHtml(it.launcher)} · ${escHtml(it.kindLabel)} · <span class="mono">${escHtml(it.path)}</span></div>
        </div>
        <div class="quick-row-right">
          <span class="badge ${it.safeToClean ? 'badge-green' : 'badge-amber'}">${formatBytes(it.sizeBytes)}</span>
          <button class="btn btn-ghost btn-xs" data-explorer="${escHtml(it.path)}">Avaa</button>
          <button class="btn btn-danger btn-xs" data-delete-path="${escHtml(it.path)}" data-delete-name="${escHtml(it.name)}" data-delete-size="${it.sizeBytes}">Poista</button>
        </div>
      </div>
    `).join('');
    wireActionButtons(el);
  }

  function kindBadgeClass(item) {
    if (item.safeToClean) return 'badge-green';
    switch (item.kind) {
      case 'orphan': return 'badge-amber';
      case 'workshop': return 'badge-purple';
      case 'vm_disk': return 'badge-red';
      case 'game': return 'badge-blue';
      default: return 'badge-gray';
    }
  }

  function renderLaunchers() {
    const data = state.launchersData;
    if (!data) return;

    $('statLauncherTotal').textContent = formatBytes(data.totalBytes || 0);
    $('statLauncherCleanable').textContent = formatBytes(data.cleanableBytes || 0);
    $('statLauncherCount').textContent = formatNumber((data.items || []).length);

    // Build launcher filter pills
    const sums = data.launcherSums || {};
    const launcherNames = Object.keys(sums).sort((a, b) => sums[b] - sums[a]);
    const pillsEl = $('launcherPills');
    pillsEl.innerHTML = `
      <button class="pill ${state.activeLauncherFilter === 'all' ? 'active' : ''}" data-lfilter="all">
        Kaikki <span class="pill-size">${formatBytes(data.totalBytes)}</span>
      </button>
    ` + launcherNames.map((name) => `
      <button class="pill ${state.activeLauncherFilter === name ? 'active' : ''}" data-lfilter="${escHtml(name)}">
        ${escHtml(name)} <span class="pill-size">${formatBytes(sums[name])}</span>
      </button>
    `).join('');

    pillsEl.querySelectorAll('[data-lfilter]').forEach((btn) => {
      btn.addEventListener('click', () => {
        state.activeLauncherFilter = btn.dataset.lfilter;
        renderLaunchers();
      });
    });

    // Apply filters
    const q = ($('launcherSearch').value || '').trim().toLowerCase();
    const kindFilter = $('launcherKindFilter').value || 'all';
    const items = (data.items || []).filter((it) => {
      if (state.activeLauncherFilter !== 'all' && it.launcher !== state.activeLauncherFilter) return false;
      if (kindFilter === 'cleanable' && !it.safeToClean) return false;
      if (kindFilter !== 'all' && kindFilter !== 'cleanable' && it.kind !== kindFilter) return false;
      if (q && !it.name.toLowerCase().includes(q) && !it.path.toLowerCase().includes(q) && !it.launcher.toLowerCase().includes(q)) {
        return false;
      }
      return true;
    });

    const tbody = $('launchersTableBody');
    if (!items.length) {
      tbody.innerHTML = '<tr><td colspan="5" class="empty-cell">Valituilla suodattimilla ei löytynyt kohteita.</td></tr>';
      return;
    }

    tbody.innerHTML = items.map((it) => `
      <tr>
        <td>
          <div class="cell-title">${escHtml(it.name)}</div>
          <div class="cell-sub mono">${escHtml(it.path)}</div>
          ${it.description ? `<div class="cell-desc">${escHtml(it.description)}</div>` : ''}
        </td>
        <td><span class="badge badge-gray">${escHtml(it.launcher)}</span></td>
        <td><span class="badge ${kindBadgeClass(it)}">${escHtml(it.kindLabel)}</span></td>
        <td style="text-align:right" class="size-val mono">${formatBytes(it.sizeBytes)}</td>
        <td>
          <div class="row-actions">
            <button class="btn btn-ghost btn-xs" data-explorer="${escHtml(it.path)}">Avaa kansiossa</button>
            <button class="btn btn-danger btn-xs" data-delete-path="${escHtml(it.path)}" data-delete-name="${escHtml(it.name)}" data-delete-size="${it.sizeBytes}">Poista</button>
          </div>
        </td>
      </tr>
    `).join('');

    wireActionButtons(tbody);
  }

  // ==================== INSTALLED APPS ====================

  async function loadApps(refresh = false) {
    if (refresh || !state.appsLoaded) {
      $('appsTableBody').innerHTML = '<tr><td colspan="5" class="empty-cell">Luetaan Windowsin rekisteristä asennettuja sovelluksia ja lasketaan kansioiden kokoja…</td></tr>';
    }
    try {
      const list = await apiGet('/api/apps' + (refresh ? '?refresh=1' : ''));
      state.appsData = list || [];
      state.appsLoaded = true;
      $('badgeApps').textContent = formatNumber(state.appsData.length);
      renderApps();
    } catch (err) {
      toast('Sovelluslistan luku epäonnistui: ' + err.message, true);
    }
  }

  function renderApps() {
    const q = ($('appsSearch').value || '').trim().toLowerCase();
    const sortBy = $('appsSort').value || 'size';
    const showSys = $('appsShowSystem').checked;

    let list = state.appsData.filter((a) => {
      if (!showSys && a.systemComponent) return false;
      if (q && !(a.name || '').toLowerCase().includes(q) && !(a.publisher || '').toLowerCase().includes(q) && !(a.installLocation || '').toLowerCase().includes(q)) {
        return false;
      }
      return true;
    });

    list = list.slice().sort((a, b) => {
      if (sortBy === 'name') return (a.name || '').localeCompare(b.name || '', 'fi');
      if (sortBy === 'date') return (b.installDate || '').localeCompare(a.installDate || '');
      return (b.sizeBytes || 0) - (a.sizeBytes || 0);
    });

    const totalSize = list.reduce((acc, a) => acc + (a.sizeBytes || 0), 0);
    $('statAppsCount').textContent = formatNumber(list.length);
    $('statAppsTotal').textContent = formatBytes(totalSize);

    const tbody = $('appsTableBody');
    if (!list.length) {
      tbody.innerHTML = '<tr><td colspan="5" class="empty-cell">Sovelluksia ei löytynyt.</td></tr>';
      return;
    }

    tbody.innerHTML = list.map((a) => {
      const srcNote = a.sizeSource === 'disk' ? 'levyltä mitattu' : a.sizeSource === 'registry' ? 'rekisteriarvio' : '';
      return `
        <tr>
          <td>
            <div class="cell-title">
              <span>${escHtml(a.name)}</span>
              ${a.version ? `<span class="muted small">v${escHtml(a.version)}</span>` : ''}
              ${a.source === 'Store' ? '<span class="badge badge-blue">Store</span>' : ''}
            </div>
            ${a.installLocation ? `<div class="cell-sub mono">${escHtml(a.installLocation)}</div>` : ''}
          </td>
          <td class="muted">${escHtml(a.publisher || '—')}</td>
          <td class="muted mono">${escHtml(a.installDate || '—')}</td>
          <td style="text-align:right" class="size-val mono">
            ${a.sizeBytes > 0 ? formatBytes(a.sizeBytes) : '<span class="muted">—</span>'}
            ${srcNote ? `<span class="size-sub">${srcNote}</span>` : ''}
          </td>
          <td>
            <div class="row-actions">
              ${a.installLocation ? `<button class="btn btn-ghost btn-xs" data-explorer="${escHtml(a.installLocation)}">Kansio</button>` : ''}
              ${a.uninstallString ? `<button class="btn btn-danger btn-xs" data-uninstall="${escHtml(a.uninstallString)}" data-appname="${escHtml(a.name)}">Poista asennus</button>` : ''}
            </div>
          </td>
        </tr>
      `;
    }).join('');

    wireActionButtons(tbody);
    tbody.querySelectorAll('[data-uninstall]').forEach((btn) => {
      btn.addEventListener('click', () => runUninstaller(btn.dataset.uninstall, btn.dataset.appname));
    });
  }

  // ==================== LARGEST FILES ====================

  async function loadLargestFiles() {
    const cat = $('filesCategory').value || 'all';
    const q = $('filesSearch').value || '';
    try {
      const files = await apiGet(`/api/largest-files?category=${encodeURIComponent(cat)}&q=${encodeURIComponent(q)}&limit=200`);
      state.largestFiles = files || [];
      renderLargestFiles();
    } catch (err) {
      toast('Tiedostolistan lataus epäonnistui: ' + err.message, true);
    }
  }

  function renderLargestFiles() {
    const tbody = $('filesTableBody');
    if (!state.largestFiles.length) {
      tbody.innerHTML = '<tr><td colspan="4" class="empty-cell">Ei tiedostoja näytettäväksi — skannaa ensin asema.</td></tr>';
      return;
    }

    tbody.innerHTML = state.largestFiles.map((f) => {
      const meta = CATEGORIES[f.category] || CATEGORIES.other;
      return `
        <tr>
          <td>
            <div class="cell-title">${escHtml(f.name)}</div>
            <div class="cell-sub mono">${escHtml(f.dir)}</div>
          </td>
          <td>
            <span class="badge badge-gray">
              <span class="legend-dot" style="display:inline-block;width:8px;height:8px;background:${meta.color};margin-right:5px"></span>
              ${meta.label}
            </span>
          </td>
          <td style="text-align:right" class="size-val mono">${formatBytes(f.size)}</td>
          <td>
            <div class="row-actions">
              <button class="btn btn-ghost btn-xs" data-explorer="${escHtml(f.path)}">Avaa kansiossa</button>
              <button class="btn btn-danger btn-xs" data-delete-path="${escHtml(f.path)}" data-delete-name="${escHtml(f.name)}" data-delete-size="${f.size}">Poista</button>
            </div>
          </td>
        </tr>
      `;
    }).join('');

    wireActionButtons(tbody);
  }

  // ==================== ACTIONS (EXPLORER / DELETE / UNINSTALL) ====================

  function wireActionButtons(container) {
    container.querySelectorAll('[data-explorer]').forEach((btn) => {
      btn.addEventListener('click', (e) => {
        e.stopPropagation();
        openInExplorer(btn.dataset.explorer);
      });
    });
    container.querySelectorAll('[data-delete-path]').forEach((btn) => {
      btn.addEventListener('click', (e) => {
        e.stopPropagation();
        askDelete(btn.dataset.deletePath, btn.dataset.deleteName, Number(btn.dataset.deleteSize || 0));
      });
    });
  }

  async function openInExplorer(path) {
    try {
      const res = await apiPost('/api/action/open', { path });
      if (res.message) toast(res.message);
    } catch (err) {
      toast('Kansion avaus epäonnistui: ' + err.message, true);
    }
  }

  async function runUninstaller(uninstallString, name) {
    try {
      const res = await apiPost('/api/action/uninstall', { uninstallString, name });
      toast(res.message || 'Poisto-ohjelma käynnistetty: ' + name);
    } catch (err) {
      toast('Poisto-ohjelman käynnistys epäonnistui: ' + err.message, true);
    }
  }

  function askDelete(path, name, size) {
    state.pendingDelete = { path, name, size };
    $('modalTargetName').textContent = name;
    $('modalTargetPath').textContent = path;
    $('modalTargetSize').textContent = 'Vapautuva tila: ' + formatBytes(size);
    $('modalPermanentCheck').checked = false;
    $('btnConfirmDelete').textContent = 'Siirrä roskakoriin';
    $('deleteModal').hidden = false;
  }

  function closeDeleteModal() {
    $('deleteModal').hidden = true;
    state.pendingDelete = null;
  }

  async function confirmDelete() {
    if (!state.pendingDelete) return;
    const { path } = state.pendingDelete;
    const permanent = $('modalPermanentCheck').checked;
    const btn = $('btnConfirmDelete');
    btn.disabled = true;
    btn.textContent = 'Poistetaan…';
    try {
      const res = await apiPost('/api/action/delete', { path, permanent });
      toast(res.message || 'Poistettu');
      closeDeleteModal();
      // Refresh active views seamlessly
      await Promise.all([
        state.treemapRoot ? loadTreemapAndTree(state.currentTreemapPath) : Promise.resolve(),
        state.launchersData ? loadLaunchers(false) : Promise.resolve(),
        state.scanSummary ? loadLargestFiles() : Promise.resolve(),
        loadDrives(),
      ]);
    } catch (err) {
      toast('Poisto epäonnistui: ' + err.message, true);
    } finally {
      btn.disabled = false;
      btn.textContent = permanent ? 'Poista pysyvästi' : 'Siirrä roskakoriin';
    }
  }

  // ==================== SSE LIVE EVENTS ====================

  function connectEvents() {
    const es = new EventSource('/api/events');
    es.addEventListener('progress', (ev) => {
      try {
        handleProgress(JSON.parse(ev.data));
      } catch (_) {}
    });
    es.onerror = () => {
      es.close();
      setTimeout(connectEvents, 2000);
    };
  }

  // ==================== INIT ====================

  async function init() {
    buildLegend();
    setupTreemapEvents();

    // Navigation
    document.querySelectorAll('.nav-item').forEach((btn) => {
      btn.addEventListener('click', () => switchView(btn.dataset.view));
    });
    $('btnGoLaunchers').addEventListener('click', () => switchView('launchers'));
    $('btnGoTreemap').addEventListener('click', () => switchView('treemap'));

    // Controls
    $('btnRefreshDrives').addEventListener('click', loadDrives);
    $('btnStartCustomScan').addEventListener('click', () => startScan($('customScanPath').value));
    $('customScanPath').addEventListener('keydown', (e) => {
      if (e.key === 'Enter') startScan($('customScanPath').value);
    });
    $('btnCancelScan').addEventListener('click', cancelScan);
    $('btnCancelScanSide').addEventListener('click', cancelScan);

    // Launchers filters
    $('btnRefreshLaunchers').addEventListener('click', () => loadLaunchers(true));
    $('launcherSearch').addEventListener('input', renderLaunchers);
    $('launcherKindFilter').addEventListener('change', renderLaunchers);

    // Apps filters
    $('btnRefreshApps').addEventListener('click', () => loadApps(true));
    $('appsSearch').addEventListener('input', renderApps);
    $('appsSort').addEventListener('change', renderApps);
    $('appsShowSystem').addEventListener('change', renderApps);

    // Largest files filters
    $('filesCategory').addEventListener('change', loadLargestFiles);
    let fileTimer;
    $('filesSearch').addEventListener('input', () => {
      clearTimeout(fileTimer);
      fileTimer = setTimeout(loadLargestFiles, 180);
    });

    // Delete modal
    $('btnCloseModal').addEventListener('click', closeDeleteModal);
    $('btnCancelDelete').addEventListener('click', closeDeleteModal);
    $('btnConfirmDelete').addEventListener('click', confirmDelete);
    $('modalPermanentCheck').addEventListener('change', (e) => {
      $('btnConfirmDelete').textContent = e.target.checked ? 'Poista pysyvästi' : 'Siirrä roskakoriin';
    });
    $('deleteModal').addEventListener('click', (e) => {
      if (e.target === $('deleteModal')) closeDeleteModal();
    });

    // Quit app
    $('btnQuitApp').addEventListener('click', async () => {
      try {
        await apiPost('/api/shutdown');
      } catch (_) {}
      window.close();
      document.body.innerHTML = '<div style="display:flex;height:100vh;align-items:center;justify-content:center;color:#8b9bb4;font-family:Segoe UI,sans-serif">Levysiivooja suljettu. Voit sulkea tämän ikkunan.</div>';
    });

    // Initial data bootstrap
    try {
      const info = await apiGet('/api/info');
      $('envBadge').textContent = info.demoMode ? 'DEMO-TILA' : `${info.os.toUpperCase()} · v${info.version}`;
    } catch (_) {}

    connectEvents();
    await loadDrives();
    await refreshAfterScan();
    // Kick off launchers & apps discovery in background immediately so badges populate quickly
    loadLaunchers(false);
    loadApps(false);
  }

  document.addEventListener('DOMContentLoaded', init);
})();
