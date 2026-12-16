// IFV Search: interface sobre a API do google-maps-scraper.
(function () {
    'use strict';

    // Quantidade escolhida -> profundidade de rolagem no Maps e tempo limite padrão.
    var QTY = {
        20: { depth: 2, label: '~1 min', max: 600 },
        60: { depth: 5, label: '~3 min', max: 1200 },
        120: { depth: 10, label: '~6 min', max: 1800 },
        200: { depth: 18, label: '15+ min', max: 3600 }
    };

    var STATUS = { pending: 'Na fila', working: 'Buscando', ok: 'Concluída', failed: 'Falhou', stopped: 'Interrompida' };

    var $ = function (id) { return document.getElementById(id); };

    var state = {
        qty: 60,
        radiusKm: 5,
        email: false,
        geo: null,          // { lat, lon, label }
        jobs: [],
        counts: {},         // jobId -> nº de empresas
        selected: null,     // job selecionado
        bundle: {},         // jobId -> incluir na planilha junta
        places: [],
        jobPlaces: {},      // jobId -> empresas da busca
        focusKey: '',
        pendingFocus: '',
        marks: {},
        filter: 'all',
        sort: 'none',
        view: 'map'
    };

    // ---------- Mapa ----------

    var map = L.map('map', { zoomControl: false, attributionControl: true })
        .setView([-23.5505, -46.6333], 12);
    L.control.zoom({ position: 'bottomright' }).addTo(map);
    map.attributionControl.setPrefix('Leaflet');
    L.tileLayer('https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png', {
        maxZoom: 19,
        subdomains: 'abc',
        attribution: '&copy; OpenStreetMap'
    }).addTo(map);

    var circle = null;
    var markers = L.layerGroup().addTo(map);
    var markerByKey = {};

    function panelOffset() {
        return window.innerWidth > 900 ? [440, 40] : [40, 40];
    }

    function drawCircle(lat, lon, km, fit) {
        if (circle) map.removeLayer(circle);
        circle = L.circle([lat, lon], {
            radius: km * 1000,
            color: '#161d3e',
            weight: 2,
            dashArray: '6 6',
            fillColor: '#161d3e',
            fillOpacity: 0.06
        }).addTo(map);
        if (fit) {
            map.flyToBounds(circle.getBounds(), {
                paddingTopLeft: panelOffset(),
                paddingBottomRight: [40, 40],
                duration: 0.8
            });
        }
    }

    function distKm(aLat, aLon, bLat, bLon) {
        var r = Math.PI / 180;
        var dLat = (bLat - aLat) * r;
        var dLon = (bLon - aLon) * r;
        var h = Math.sin(dLat / 2) * Math.sin(dLat / 2) +
            Math.cos(aLat * r) * Math.cos(bLat * r) * Math.sin(dLon / 2) * Math.sin(dLon / 2);
        return 6371 * 2 * Math.atan2(Math.sqrt(h), Math.sqrt(1 - h));
    }

    function zoomFor(km) {
        if (km <= 1.5) return 16;
        if (km <= 3) return 15;
        if (km <= 7) return 14;
        if (km <= 15) return 13;
        return 12;
    }

    // ---------- Formatação ----------

    function esc(s) {
        return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) {
            return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
        });
    }

    function digits(phone) { return String(phone || '').replace(/\D/g, ''); }

    // Celular brasileiro: DDD + 9 dígitos começando com 9.
    function whatsapp(phone) {
        var d = digits(phone);
        if (d.indexOf('55') === 0 && d.length === 13) d = d.slice(2);
        if (d.length === 11 && d.charAt(2) === '9') return '55' + d;
        return null;
    }

    function siteKind(url) {
        if (!url) return 'none';
        if (/instagram\.com|facebook\.com|linktr\.ee|wa\.me|whatsapp\.com|tiktok\.com/i.test(url)) return 'social';
        return 'site';
    }

    function domain(url) {
        return String(url).replace(/^https?:\/\//, '').replace(/^www\./, '').replace(/[?#].*$/, '').replace(/\/$/, '');
    }

    function rating(n) { return n ? n.toLocaleString('pt-BR', { minimumFractionDigits: 1, maximumFractionDigits: 1 }) : ''; }
    function int(n) { return Number(n || 0).toLocaleString('pt-BR'); }

    function dateBR(iso) {
        var d = new Date(iso);
        return d.toLocaleDateString('pt-BR') + ' ' + d.toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' });
    }

    function toast(msg) {
        var t = $('toast');
        t.textContent = msg;
        t.classList.add('on');
        clearTimeout(toast.timer);
        toast.timer = setTimeout(function () { t.classList.remove('on'); }, 2200);
    }

    var ICON = {
        list: '<svg viewBox="0 0 24 24"><path d="M8 6h12M8 12h12M8 18h12"/><circle cx="4" cy="6" r=".6"/><circle cx="4" cy="12" r=".6"/><circle cx="4" cy="18" r=".6"/></svg>',
        trash: '<svg viewBox="0 0 24 24" style="width:16px;height:16px"><path d="M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3"/></svg>',
        phone: '<svg viewBox="0 0 24 24"><path d="M5 4h4l2 5-2.5 1.5a11 11 0 0 0 5 5L15 13l5 2v4a2 2 0 0 1-2 2A16 16 0 0 1 3 6a2 2 0 0 1 2-2"/></svg>',
        globe: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18"/></svg>',
        pin: '<svg viewBox="0 0 24 24"><path d="M12 21s-7-6.1-7-11.5a7 7 0 0 1 14 0C19 14.9 12 21 12 21z"/><circle cx="12" cy="9.5" r="2.5"/></svg>',
        mail: '<svg viewBox="0 0 24 24"><rect x="3" y="5" width="18" height="14" rx="2"/><path d="m3 7 9 6 9-6"/></svg>',
        arrow: '<svg viewBox="0 0 24 24" style="width:15px;height:15px"><path d="M7 17 17 7M8 7h9v9"/></svg>'
    };

    // ---------- Formulário ----------

    function updateQtyDesc() {
        var q = QTY[state.qty];
        $('qtyDesc').textContent = 'Aproximado, leva ' + q.label + (state.email ? ' + e-mails' : '');
        $('qtyWarn').hidden = state.qty < 120;
    }

    function updateRange() {
        var el = $('radius');
        var pct = (el.value - el.min) / (el.max - el.min) * 100;
        el.style.background = 'linear-gradient(to right, #161d3e ' + pct + '%, rgba(22,29,62,0.12) ' + pct + '%)';
        $('radiusVal').textContent = el.value + ' km';
    }

    function segmented(containerId, attr, onPick) {
        $(containerId).addEventListener('click', function (e) {
            var b = e.target.closest('button');
            if (!b) return;
            Array.prototype.forEach.call(this.children, function (c) { c.classList.toggle('on', c === b); });
            onPick(b.getAttribute(attr));
        });
    }

    segmented('qty', 'data-qty', function (v) { state.qty = Number(v); updateQtyDesc(); });

    $('radius').addEventListener('input', function () {
        state.radiusKm = Number(this.value);
        updateRange();
        if (state.geo) drawCircle(state.geo.lat, state.geo.lon, state.radiusKm, false);
    });
    $('radius').addEventListener('change', function () {
        if (state.geo) drawCircle(state.geo.lat, state.geo.lon, state.radiusKm, true);
    });

    $('email').addEventListener('click', function () {
        state.email = !state.email;
        this.setAttribute('aria-pressed', String(state.email));
        updateQtyDesc();
    });

    // Geolocaliza o texto do campo "Onde?" (OpenStreetMap / Nominatim).
    var geoTimer = null;
    var geoSeq = 0;
    var hintDefault = $('locHint').innerHTML;

    function geocode(text) {
        var seq = ++geoSeq;
        $('locSpin').classList.add('on');
        var base = 'https://nominatim.openstreetmap.org/search?format=json&limit=1&accept-language=pt-BR&q=' + encodeURIComponent(text);
        return fetch(base + '&countrycodes=br')
            .then(function (r) { return r.json(); })
            .then(function (res) { return res.length ? res : fetch(base).then(function (r) { return r.json(); }); })
            .then(function (res) {
                if (seq !== geoSeq) return;
                $('locSpin').classList.remove('on');
                if (!res.length) {
                    state.geo = null;
                    $('locHint').className = 'hint';
                    $('locHint').textContent = 'Não achei esse local no mapa. A busca ainda funciona, só sem raio.';
                    return;
                }
                var parts = res[0].display_name.split(',').map(function (s) { return s.trim(); });
                state.geo = { lat: Number(res[0].lat), lon: Number(res[0].lon), label: parts.slice(0, 3).join(', ') };
                $('locHint').className = 'hint ok';
                $('locHint').textContent = state.geo.label;
                drawCircle(state.geo.lat, state.geo.lon, state.radiusKm, true);
            })
            .catch(function () {
                if (seq !== geoSeq) return;
                $('locSpin').classList.remove('on');
                state.geo = null;
            });
    }

    $('loc').addEventListener('input', function () {
        clearTimeout(geoTimer);
        var v = this.value.trim();
        if (!v) {
            state.geo = null;
            $('locHint').className = 'hint';
            $('locHint').innerHTML = hintDefault;
            if (circle) { map.removeLayer(circle); circle = null; }
            return;
        }
        geoTimer = setTimeout(function () { geocode(v); }, 650);
    });

    function cap(s) { return s.charAt(0).toUpperCase() + s.slice(1); }

    function submit() {
        var terms = $('q').value.split(',').map(function (s) { return s.trim(); }).filter(Boolean);
        var loc = $('loc').value.trim();
        $('err').textContent = '';
        if (!terms.length) { $('q').focus(); return; }

        var q = QTY[state.qty];
        var maxSel = $('maxTime').value;
        var maxTime = maxSel === 'auto' ? q.max * (state.email ? 2 : 1) : Number(maxSel);
        var shortLoc = loc ? loc.split(',')[0].trim() : '';

        var body = {
            name: terms.map(cap).join(', ') + (shortLoc ? ' · ' + cap(shortLoc) : ''),
            keywords: terms.map(function (t) { return loc ? t + ' em ' + loc : t; }),
            lang: $('lang').value,
            zoom: zoomFor(state.radiusKm),
            radius: state.radiusKm * 1000,
            depth: q.depth,
            email: state.email,
            max_time: maxTime
        };
        if (state.geo) {
            body.lat = String(state.geo.lat);
            body.lon = String(state.geo.lon);
        }

        $('go').disabled = true;
        $('go').textContent = 'Enviando...';
        fetch('/api/v1/jobs', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(body)
        })
            .then(function (r) { return r.json().then(function (j) { if (!r.ok) throw new Error(j.message || 'Erro'); return j; }); })
            .then(function (res) {
                toast('Busca enviada. As empresas vão aparecendo no mapa.');
                return loadJobs().then(function () {
                    var job = state.jobs.filter(function (j) { return j.ID === res.id; })[0];
                    if (job) selectJob(job);
                });
            })
            .catch(function (e) { $('err').textContent = 'Não consegui iniciar a busca: ' + e.message; })
            .then(function () {
                $('go').disabled = false;
                $('go').textContent = 'Buscar empresas';
            });
    }

    $('go').addEventListener('click', submit);
    ['q', 'loc'].forEach(function (id) {
        $(id).addEventListener('keydown', function (e) { if (e.key === 'Enter') submit(); });
    });

    document.addEventListener('keydown', function (e) {
        if (e.key === '/' && document.activeElement.tagName !== 'INPUT') {
            e.preventDefault();
            $('q').focus();
        }
    });

    // ---------- Suas buscas ----------

    function loadJobs() {
        return fetch('/api/v1/jobs')
            .then(function (r) { return r.json(); })
            .then(function (jobs) {
                $('engine').className = 'engine on';
                $('engine').innerHTML = '<i></i>motor online';
                state.jobs = (jobs || []).sort(function (a, b) { return new Date(b.Date) - new Date(a.Date); });
                if (state.selected) {
                    var fresh = state.jobs.filter(function (j) { return j.ID === state.selected.ID; })[0];
                    if (fresh) state.selected = fresh;
                }
                countMissing();
                renderJobs();
            })
            .catch(function () {
                $('engine').className = 'engine';
                $('engine').innerHTML = '<i></i>motor offline';
            });
    }

    function countMissing() {
        state.jobs.forEach(function (j) {
            if ((j.Status === 'ok' || j.Status === 'stopped') && state.counts[j.ID] == null) {
                state.counts[j.ID] = '...';
                fetch('/api/v1/jobs/' + j.ID + '/places')
                    .then(function (r) { return r.json(); })
                    .then(function (p) {
                        state.jobPlaces[j.ID] = p || [];
                        state.counts[j.ID] = state.jobPlaces[j.ID].length;
                        renderJobs();
                        renderToday();
                    });
            }
        });
    }

    var pendingDelete = null;
    var pendingRestart = null;

    function renderJobs() {
        var list = $('jobList');
        if (!state.jobs.length) {
            list.innerHTML = '<div class="jobs-empty">Nenhuma busca ainda. A primeira aparece aqui.</div>';
            return;
        }
        var alive = {};
        state.jobs.forEach(function (j) {
            if ((j.Status === 'ok' || j.Status === 'stopped') && state.bundle[j.ID]) alive[j.ID] = true;
        });
        state.bundle = alive;
        list.innerHTML = state.jobs.map(function (j) {
            var sel = state.selected && state.selected.ID === j.ID;
            var st = STATUS[j.Status] || j.Status;
            var meta = [];
            if (j.Status === 'working' || j.Status === 'pending') {
                meta.push('<span class="run">' + st + '</span>');
                if (sel && state.places.length) meta.push('<b>' + state.places.length + '</b> até agora');
            } else {
                meta.push(st);
                if ((j.Status === 'ok' || j.Status === 'stopped') && typeof state.counts[j.ID] === 'number') meta.push('<b>' + state.counts[j.ID] + '</b> empresas');
            }
            meta.push(dateBR(j.Date));
            if (j.Data && j.Data.email) meta.push('com e-mails');
            var conf = pendingDelete === j.ID;
            var stop = (j.Status === 'pending' || j.Status === 'working')
                ? '<button type="button" class="job-stop" data-stop="' + j.ID + '">Parar</button>'
                : '';
            var again = (j.Status === 'stopped' || j.Status === 'failed')
                ? '<button type="button" class="job-stop" data-resume="' + j.ID + '">Retomar</button>'
                    + '<button type="button" class="job-stop" data-restart="' + j.ID + '">'
                    + (pendingRestart === j.ID ? 'Reiniciar?' : 'Reiniciar') + '</button>'
                : '';
            var canBundle = j.Status === 'ok' || j.Status === 'stopped';
            var box = canBundle
                ? '<label class="job-check"><input type="checkbox" data-bundle="' + j.ID + '"' + (state.bundle[j.ID] ? ' checked' : '') + '></label>'
                : '<span class="job-check"></span>';
            return '<div class="job' + (sel ? ' sel' : '') + '" data-id="' + j.ID + '">' +
                box +
                '<div class="job-icon">' + ICON.list + '</div>' +
                '<div class="job-body"><div class="job-name">' + esc(j.Name) + '</div>' +
                '<div class="job-meta">' + meta.join(' · ') + '</div></div>' +
                stop +
                again +
                '<button type="button" class="job-del' + (conf ? ' confirm' : '') + '" data-del="' + j.ID + '" title="Excluir">' +
                (conf ? 'Excluir?' : ICON.trash) + '</button></div>';
        }).join('');
        updateBundleButton();
    }

    function bundleCount() {
        var n = 0;
        Object.keys(state.bundle).forEach(function (id) { if (state.bundle[id]) n++; });
        return n;
    }

    function updateBundleButton() {
        var n = bundleCount();
        var btn = $('bundle');
        btn.hidden = n < 2;
        btn.textContent = 'Juntar planilha (' + n + ')';
    }

    $('jobList').addEventListener('change', function (e) {
        var box = e.target.closest('[data-bundle]');
        if (!box) return;
        state.bundle[box.getAttribute('data-bundle')] = box.checked;
        updateBundleButton();
    });

    $('jobList').addEventListener('click', function (e) {
        if (e.target.closest('.job-check')) return;
        var stop = e.target.closest('[data-stop]');
        if (stop) {
            var stopId = stop.getAttribute('data-stop');
            fetch('/api/v1/jobs/' + stopId + '/stop', { method: 'POST' }).then(function (r) {
                if (!r.ok) toast('Não foi possível parar essa busca');
                return loadJobs();
            }).then(function () {
                if (state.selected && state.selected.ID === stopId) loadPlaces(false);
            });
            return;
        }
        var resume = e.target.closest('[data-resume]');
        if (resume) {
            var resumeId = resume.getAttribute('data-resume');
            fetch('/api/v1/jobs/' + resumeId + '/resume', { method: 'POST' }).then(function (r) {
                if (!r.ok) toast('Não foi possível retomar essa busca');
                return loadJobs();
            });
            return;
        }
        var restart = e.target.closest('[data-restart]');
        if (restart) {
            var restartId = restart.getAttribute('data-restart');
            if (pendingRestart !== restartId) {
                pendingRestart = restartId;
                renderJobs();
                setTimeout(function () {
                    if (pendingRestart === restartId) {
                        pendingRestart = null;
                        renderJobs();
                    }
                }, 3000);
                return;
            }
            pendingRestart = null;
            fetch('/api/v1/jobs/' + restartId + '/restart', { method: 'POST' }).then(function (r) {
                if (!r.ok) toast('Não foi possível reiniciar essa busca');
                return loadJobs();
            }).then(function () {
                if (state.selected && state.selected.ID === restartId) loadPlaces(false);
            });
            return;
        }
        var del = e.target.closest('[data-del]');
        if (del) {
            var id = del.getAttribute('data-del');
            if (pendingDelete !== id) {
                pendingDelete = id;
                renderJobs();
                setTimeout(function () { if (pendingDelete === id) { pendingDelete = null; renderJobs(); } }, 3000);
                return;
            }
            pendingDelete = null;
            fetch('/api/v1/jobs/' + id, { method: 'DELETE' }).then(function () {
                if (state.selected && state.selected.ID === id) clearSelection();
                loadJobs();
            });
            return;
        }
        var row = e.target.closest('.job');
        if (!row) return;
        var job = state.jobs.filter(function (j) { return j.ID === row.getAttribute('data-id'); })[0];
        if (job) selectJob(job);
    });

    function clearSelection() {
        state.selected = null;
        state.places = [];
        markers.clearLayers();
        markerByKey = {};
        $('livebar').hidden = true;
        renderBoard();
    }

    function jobCenter(job) {
        var d = job.Data || {};
        var lat = Number(d.lat), lon = Number(d.lon);
        if (!d.lat || !d.lon || isNaN(lat) || isNaN(lon)) return null;
        return { lat: lat, lon: lon, km: (d.radius || 5000) / 1000 };
    }

    function selectJob(job) {
        var changed = !state.selected || state.selected.ID !== job.ID;
        state.selected = job;
        if (changed) {
            state.places = [];
            state.filter = 'all';
            state.sort = 'none';
            markers.clearLayers();
            markerByKey = {};
            var c = jobCenter(job);
            if (c) drawCircle(c.lat, c.lon, c.km, true);
        }
        renderJobs();
        loadPlaces(changed);
    }

    // ---------- Empresas ----------

    function placeKey(p) { return p.link || (p.title + p.latitude + p.longitude); }

    function markOf(key) {
        return state.marks[key] || { status: '', note: '', callbackOn: '' };
    }

    function todayISO() {
        var d = new Date();
        var m = String(d.getMonth() + 1).padStart(2, '0');
        var day = String(d.getDate()).padStart(2, '0');
        return d.getFullYear() + '-' + m + '-' + day;
    }

    function dateBRShort(iso) {
        var p = String(iso || '').split('-');
        if (p.length !== 3) return iso || '';
        return p[2] + '/' + p[1] + '/' + p[0];
    }

    function untouched(p) {
        var m = markOf(placeKey(p));
        return !m.status && !m.note && !m.callbackOn;
    }

    function callFirst(p) {
        if (!untouched(p)) return false;
        if (!whatsapp(p.phone)) return false;
        var kind = siteKind(p.website);
        if (kind !== 'none' && kind !== 'social') return false;
        if (!insideRadius(p)) return false;
        if (p.review_rating && p.review_rating < 4) return false;
        return true;
    }

    function placeFacts(p) {
        var bits = [];
        if (p.owner) bits.push(esc(p.owner));
        if (p.hours === 'Fechado') bits.push('Fechado hoje');
        else if (p.hours) bits.push('Hoje ' + esc(p.hours));
        var when = markOf(placeKey(p)).callbackOn;
        if (when) bits.push('Retornar ' + dateBRShort(when));
        return bits.length ? '<div class="t-cat">' + bits.join(' · ') + '</div>' : '';
    }

    function statusLabel(status) {
        if (status === 'contacted') return 'Já falei';
        if (status === 'do_not_contact') return 'Não contatar';
        return '';
    }

    function editingMark() {
        var el = document.activeElement;
        return !!(el && el.classList && (el.classList.contains('mark-note') || el.classList.contains('mark-date')));
    }

    function markControls(p) {
        var key = placeKey(p);
        var mark = markOf(key);
        function btn(status, label) {
            var on = mark.status === status ? ' on' : '';
            return '<button type="button" class="mark' + on + '" data-mark="' + status + '" data-key="' + esc(key) + '">' + label + '</button>';
        }
        return '<div class="marks">' +
            btn('contacted', 'Já falei') +
            btn('do_not_contact', 'Não contatar') +
            '<label class="mark-when">Retornar <input type="date" class="mark-date" data-key="' + esc(key) + '" value="' + esc(mark.callbackOn || '') + '"></label>' +
            '<input class="mark-note" data-key="' + esc(key) + '" value="' + esc(mark.note) + '" placeholder="Observação">' +
            '</div>';
    }

    function refreshPopups() {
        state.places.forEach(function (p) {
            var marker = markerByKey[placeKey(p)];
            if (marker) marker.setPopupContent(popupHtml(p));
        });
    }

    function persistMark(key, status, note, callbackOn, rerender) {
        callbackOn = callbackOn || '';
        var prev = state.marks[key] ? { status: state.marks[key].status, note: state.marks[key].note, callbackOn: state.marks[key].callbackOn || '' } : null;
        if (!status && !note && !callbackOn) delete state.marks[key];
        else state.marks[key] = { status: status, note: note, callbackOn: callbackOn };
        if (rerender) {
            renderBoard(true);
            refreshPopups();
        }
        renderToday();
        fetch('/api/v1/marks', {
            method: 'PUT',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ key: key, status: status, note: note, callback_on: callbackOn })
        }).then(function (r) {
            if (!r.ok) throw new Error('save');
        }).catch(function () {
            if (prev) state.marks[key] = prev;
            else delete state.marks[key];
            renderBoard(true);
            refreshPopups();
            renderToday();
            toast('Não consegui gravar a marca');
        });
    }

    function loadMarks() {
        return fetch('/api/v1/marks')
            .then(function (r) { return r.json(); })
            .then(function (list) {
                state.marks = {};
                if (!Array.isArray(list)) return;
                list.forEach(function (m) {
                    if (m && m.key) state.marks[m.key] = { status: m.status || '', note: m.note || '', callbackOn: m.callback_on || '' };
                });
                renderBoard();
                refreshPopups();
                renderToday();
            })
            .catch(function () { toast('Não consegui carregar as marcas'); });
    }

    function dueItems() {
        var today = todayISO();
        var seen = {};
        var items = [];
        state.jobs.forEach(function (job) {
            var places = state.jobPlaces[job.ID];
            if (!places) return;
            places.forEach(function (p) {
                var key = placeKey(p);
                var when = markOf(key).callbackOn;
                if (!when || when > today) return;
                if (!seen[key]) {
                    seen[key] = { place: p, when: when, jobs: [job] };
                    items.push(seen[key]);
                } else {
                    var already = seen[key].jobs.some(function (j) { return j.ID === job.ID; });
                    if (!already) seen[key].jobs.push(job);
                }
            });
        });
        items.sort(function (a, b) {
            if (a.when < b.when) return -1;
            if (a.when > b.when) return 1;
            return 0;
        });
        return items;
    }

    function renderToday() {
        var box = $('today');
        var list = $('todayList');
        if (!box || !list) return;
        var items = dueItems();
        renderToday.items = items;
        box.hidden = !items.length;
        list.innerHTML = items.map(function (item, i) {
            var names = item.jobs.map(function (j) { return esc(j.Name); }).join(' · ');
            var when = item.when < todayISO() ? dateBRShort(item.when) : 'hoje';
            return '<button type="button" class="today-item" data-today-i="' + i + '">' +
                '<span class="today-name">' + esc(item.place.title) + '</span>' +
                '<span class="today-meta">' + names + ' · ' + when + '</span></button>';
        }).join('');
    }

    function indexOfKey(list, key) {
        for (var i = 0; i < list.length; i++) if (placeKey(list[i]) === key) return i;
        return -1;
    }

    function highlightPlace(key) {
        state.focusKey = key;
        if (indexOfKey(renderBoard.rows || [], key) < 0) state.filter = 'all';
        renderBoard(true);
        var idx = indexOfKey(renderBoard.rows || [], key);
        if (idx < 0) return;
        var tr = document.querySelector('#rows tr[data-i="' + idx + '"]');
        if (!tr) return;
        tr.scrollIntoView({ block: 'center', inline: 'nearest' });
    }

    function openLead(job, key) {
        state.filter = 'all';
        state.focusKey = key;
        state.pendingFocus = key;
        setView('board');
        selectJob(job);
    }

    $('todayList').addEventListener('click', function (e) {
        var row = e.target.closest('[data-today-i]');
        if (!row) return;
        var item = renderToday.items[Number(row.getAttribute('data-today-i'))];
        if (!item || !item.jobs.length) return;
        openLead(item.jobs[0], placeKey(item.place));
    });

    function popupHtml(p) {
        var wa = whatsapp(p.phone);
        var links = [];
        if (p.phone) {
            links.push(wa
                ? '<a href="https://wa.me/' + wa + '" target="_blank" rel="noopener">' + ICON.phone + esc(p.phone) + ' · WhatsApp</a>'
                : '<a href="tel:' + digits(p.phone) + '">' + ICON.phone + esc(p.phone) + '</a>');
        }
        if (p.website) links.push('<a href="' + esc(p.website) + '" target="_blank" rel="noopener">' + ICON.globe + esc(domain(p.website)) + '</a>');
        if (p.emails) links.push('<a href="mailto:' + esc(p.emails.split(',')[0]) + '">' + ICON.mail + esc(p.emails.split(',')[0]) + '</a>');
        if (p.link) links.push('<a href="' + esc(p.link) + '" target="_blank" rel="noopener">' + ICON.pin + 'Abrir no Google Maps</a>');
        return '<div class="pop-title">' + esc(p.title) + '</div>' +
            '<div class="pop-cat">' + esc([p.category, p.borough].filter(Boolean).join(' · ')) + '</div>' +
            placeFacts(p) +
            (siteKind(p.website) === 'none' ? '<div style="margin-top:8px"><span class="tag dark">Sem site</span></div>' : '') +
            (p.review_rating ? '<div class="pop-rate">★ <b>' + rating(p.review_rating) + '</b> <span class="pop-count">(' + int(p.review_count) + ' avaliações)</span></div>' : '') +
            (links.length ? '<div class="pop-links">' + links.join('') + '</div>' : '') +
            '<div class="pop-marks">' + markControls(p) + '</div>';
    }

    function addMarkers(list) {
        var c = state.selected ? jobCenter(state.selected) : null;
        list.forEach(function (p) {
            if (!p.located) return;
            var key = placeKey(p);
            if (markerByKey[key]) return;
            var out = c && distKm(c.lat, c.lon, p.latitude, p.longitude) > c.km;
            var m = L.marker([p.latitude, p.longitude], {
                icon: L.divIcon({ className: '', html: '<div class="pin' + (out ? ' out' : '') + '"></div>', iconSize: [14, 14], iconAnchor: [7, 7] })
            }).bindPopup(popupHtml(p), { closeButton: false, offset: [0, -4] });
            markers.addLayer(m);
            markerByKey[key] = m;
        });
    }

    function loadPlaces(fit) {
        var job = state.selected;
        if (!job) return Promise.resolve();
        return fetch('/api/v1/jobs/' + job.ID + '/places')
            .then(function (r) { return r.json(); })
            .then(function (places) {
                if (!state.selected || state.selected.ID !== job.ID) return;
                // Durante a busca o CSV está sendo escrito: nunca regride a lista.
                if (places.length < state.places.length) return;
                state.places = places;
                state.jobPlaces[job.ID] = places;
                if (job.Status === 'ok' || job.Status === 'stopped') state.counts[job.ID] = places.length;
                addMarkers(places);
                var located = places.filter(function (p) { return p.located; });
                if (fit && located.length && !jobCenter(job)) {
                    map.flyToBounds(L.latLngBounds(located.map(function (p) { return [p.latitude, p.longitude]; })), {
                        paddingTopLeft: panelOffset(), paddingBottomRight: [40, 40], duration: 0.8
                    });
                }
                renderLive();
                renderJobs();
                renderBoard();
                renderToday();
                if (state.pendingFocus) {
                    var focus = state.pendingFocus;
                    state.pendingFocus = '';
                    highlightPlace(focus);
                }
            });
    }

    function renderLive() {
        var job = state.selected;
        if (!job) { $('livebar').hidden = true; return; }
        var running = job.Status === 'working' || job.Status === 'pending';
        $('livebar').hidden = state.view !== 'map';
        $('liveDot').className = 'live-dot' + (running ? ' run' : '');
        var n = state.places.length;
        $('liveText').innerHTML = running
            ? (job.Status === 'pending' ? 'Na fila, já começa' : 'Buscando: <b>' + n + '</b> empresas até agora')
            : (job.Status === 'stopped' ? 'Interrompida · ' : '') + '<b>' + n + '</b> empresas em ' + esc(job.Name);
        $('liveDownload').hidden = running || !n;
    }

    // ---------- Painel ----------

    function filtered() {
        var txt = $('filterText').value.trim().toLowerCase();
        return state.places.filter(function (p) {
            var k = siteKind(p.website);
            if (state.filter === 'nosite' && k !== 'none') return false;
            if (state.filter === 'social' && k !== 'social') return false;
            if (state.filter === 'whats' && !whatsapp(p.phone)) return false;
            if (state.filter === 'email' && !p.emails) return false;
            var mark = markOf(placeKey(p));
            if (state.filter === 'contacted' && mark.status !== 'contacted') return false;
            if (state.filter === 'donot' && mark.status !== 'do_not_contact') return false;
            if (state.filter === 'radius' && !insideRadius(p)) return false;
            if (state.filter === 'callfirst' && !callFirst(p)) return false;
            if (state.filter === 'fresh' && !untouched(p)) return false;
            if (state.filter === 'callback' && (!mark.callbackOn || mark.callbackOn > todayISO())) return false;
            if (txt && (p.title + ' ' + p.borough + ' ' + p.category + ' ' + p.emails).toLowerCase().indexOf(txt) < 0) return false;
            return true;
        });
    }

    function insideRadius(p) {
        if (!p.located) return false;
        var c = state.selected ? jobCenter(state.selected) : null;
        if (!c) return true;
        return distKm(c.lat, c.lon, p.latitude, p.longitude) <= c.km + 0.001;
    }

    function sorted(rows) {
        var list = rows.slice();
        if (state.sort === 'rating') {
            list.sort(function (a, b) { return (b.review_rating || 0) - (a.review_rating || 0); });
        } else if (state.sort === 'reviews') {
            list.sort(function (a, b) { return (b.review_count || 0) - (a.review_count || 0); });
        }
        return list;
    }

    function emailCell(p) {
        if (!p.emails) return '<span class="t-cat">sem e-mail</span>';
        var parts = p.emails.split(',').map(function (s) { return s.trim(); }).filter(Boolean);
        var extra = parts.length > 1 ? '<span class="tag">+' + (parts.length - 1) + '</span>' : '';
        return '<a class="t-site" href="mailto:' + esc(parts[0]) + '">' + esc(parts[0]) + '</a>' + extra;
    }

    function forExport(rows) {
        return rows.filter(function (p) { return markOf(placeKey(p)).status !== 'do_not_contact'; });
    }

    function renderBoard(force) {
        if (!force && editingMark()) return;
        var job = state.selected;
        $('boardEmpty').hidden = !!job;
        $('boardMain').hidden = !job;
        if (!job) return;

        var all = state.places;
        var running = job.Status === 'working' || job.Status === 'pending';
        $('boardTitle').textContent = job.Name;
        $('boardMeta').textContent = (running ? 'Buscando agora · ' : (job.Status === 'stopped' ? 'Interrompida · ' : '')) + dateBR(job.Date) + ' · ' + (job.Data.keywords || []).join(', ');
        var worked = all.filter(function (p) { return !untouched(p); }).length;
        $('progressText').textContent = worked + ' de ' + all.length + (all.length === 1 ? ' trabalhada' : ' trabalhadas');
        $('nextLead').disabled = !all.some(function (p) { return untouched(p); });

        var rated = all.filter(function (p) { return p.review_rating; });
        var avg = rated.length ? rated.reduce(function (s, p) { return s + p.review_rating; }, 0) / rated.length : 0;
        var stats = [
            [int(all.length), 'Empresas'],
            [int(all.filter(function (p) { return whatsapp(p.phone); }).length), 'Com WhatsApp'],
            [int(all.filter(function (p) { return siteKind(p.website) === 'none'; }).length), 'Sem site'],
            [int(all.filter(function (p) { return siteKind(p.website) === 'social'; }).length), 'Só rede social'],
            [avg ? rating(avg) : '-', 'Nota média']
        ];
        $('stats').innerHTML = stats.map(function (s) {
            return '<div class="stat"><div class="stat-n">' + s[0] + '</div><div class="stat-l">' + s[1] + '</div></div>';
        }).join('');

        Array.prototype.forEach.call($('filters').children, function (b) {
            b.classList.toggle('on', b.getAttribute('data-f') === state.filter);
        });

        var rows = sorted(filtered());
        var sortHead = $('sortNota');
        if (sortHead) {
            sortHead.textContent = state.sort === 'rating' ? 'Nota ↓' : (state.sort === 'reviews' ? 'Avaliações ↓' : 'Nota');
        }
        $('download').textContent = 'Baixar planilha (' + forExport(rows).length + ')';
        if (!rows.length) {
            $('rows').innerHTML = '<tr><td colspan="7" class="t-empty">' +
                (all.length ? 'Nenhuma empresa nesse filtro.' : (running ? 'As empresas aparecem aqui conforme a busca anda.' : 'Essa busca não trouxe empresas.')) +
                '</td></tr>';
            return;
        }
        $('rows').innerHTML = rows.map(function (p, i) {
            var k = siteKind(p.website);
            var stopped = markOf(placeKey(p)).status === 'do_not_contact';
            var where = p.located ? '' : '<span class="tag">Sem localização</span>';
            var site = k === 'none' ? '<span class="tag dark">Sem site</span>'
                : '<a class="t-site" href="' + esc(p.website) + '" target="_blank" rel="noopener">' + esc(domain(p.website)) + '</a>' +
                  (k === 'social' ? '<span class="tag">Rede social</span>' : '');
            var wa = whatsapp(p.phone);
            var phone = !p.phone ? '<span class="t-cat">sem telefone</span>'
                : wa ? '<a class="mono" href="https://wa.me/' + wa + '" target="_blank" rel="noopener">' + esc(p.phone) + '</a><span class="wa">WHATS</span>'
                : '<a class="mono" href="tel:' + digits(p.phone) + '">' + esc(p.phone) + '</a>';
            var focused = placeKey(p) === state.focusKey;
            return '<tr class="' + (stopped ? 'stopped ' : '') + (focused ? 'focus' : '') + '" data-i="' + i + '">' +
                '<td><div class="t-name">' + esc(p.title) + '</div><div class="t-cat">' + esc(p.category) + where + '</div>' + placeFacts(p) + markControls(p) + '</td>' +
                '<td>' + esc(p.borough) + '</td>' +
                '<td class="num">' + (p.review_rating ? '★ ' + rating(p.review_rating) + ' <span class="t-cat">(' + int(p.review_count) + ')</span>' : '') + '</td>' +
                '<td>' + phone + '</td>' +
                '<td>' + emailCell(p) + '</td>' +
                '<td>' + site + '</td>' +
                '<td>' + (p.link ? '<a href="' + esc(p.link) + '" target="_blank" rel="noopener" title="Abrir no Google Maps">' + ICON.arrow + '</a>' : '') + '</td>' +
                '</tr>';
        }).join('');
        renderBoard.rows = rows;
    }

    segmented('filters', 'data-f', function (v) { state.filter = v; renderBoard(); });

    $('nextLead').addEventListener('click', function () {
        var list = sorted(state.places.slice());
        var start = 0;
        if (state.focusKey) {
            var at = indexOfKey(list, state.focusKey);
            if (at >= 0) start = at + 1;
        }
        var found = null;
        var i;
        for (i = start; i < list.length; i++) if (untouched(list[i])) { found = list[i]; break; }
        if (!found) {
            for (i = 0; i < start; i++) if (untouched(list[i])) { found = list[i]; break; }
        }
        if (!found || (state.focusKey && placeKey(found) === state.focusKey)) {
            toast('Não há próxima');
            return;
        }
        var visible = filtered().some(function (p) { return placeKey(p) === placeKey(found); });
        if (!visible) state.filter = 'all';
        highlightPlace(placeKey(found));
    });
    $('filterText').addEventListener('input', renderBoard);

    // Clicar numa linha leva pro pin no mapa.
    $('rows').addEventListener('click', function (e) {
        if (e.target.closest('a, button, input, .marks')) return;
        var tr = e.target.closest('tr[data-i]');
        if (!tr) return;
        var p = renderBoard.rows[Number(tr.getAttribute('data-i'))];
        var m = markerByKey[placeKey(p)];
        if (!m) {
            toast('Sem localização no mapa');
            return;
        }
        setView('map');
        if (m) {
            map.flyTo(m.getLatLng(), 16, { duration: 0.6 });
            setTimeout(function () { m.openPopup(); }, 650);
        }
    });

    function setView(v) {
        state.view = v;
        Array.prototype.forEach.call($('viewSeg').children, function (b) {
            b.classList.toggle('on', b.getAttribute('data-view') === v);
        });
        $('board').hidden = v !== 'board';
        renderLive();
        if (v === 'board') renderBoard();
    }
    segmented('viewSeg', 'data-view', setView);

    // ---------- Exportação ----------

    function csvCell(v) {
        v = String(v == null ? '' : v);
        return /[";\n]/.test(v) ? '"' + v.replace(/"/g, '""') + '"' : v;
    }

    function slug(s) {
        return s.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');
    }

    // Planilha no padrão do Excel brasileiro: ponto e vírgula, vírgula decimal e BOM.
    function fillEmpty(dst, src, fields) {
        fields.forEach(function (f) {
            if (!dst[f] && src[f]) dst[f] = src[f];
        });
    }

    // Mesma empresa em mais de uma busca vira uma linha. O link do Google Maps
    // identifica; sem link, nome + coordenadas. A busca com mais avaliações
    // empresta a nota, e campos vazios são preenchidos pela outra cópia.
    function mergePlaces(groups) {
        var order = [];
        var byKey = {};
        groups.forEach(function (g) {
            (g.places || []).forEach(function (p) {
                var key = placeKey(p);
                if (!byKey[key]) {
                    byKey[key] = { place: Object.assign({}, p), searches: [g.name] };
                    order.push(key);
                    return;
                }
                var cur = byKey[key];
                if (cur.searches.indexOf(g.name) < 0) cur.searches.push(g.name);
                var dst = cur.place;
                fillEmpty(dst, p, ['phone', 'website', 'emails', 'address', 'category', 'borough', 'city', 'link', 'title', 'owner', 'hours']);
                if (!dst.located && p.located) {
                    dst.located = true;
                    dst.latitude = p.latitude;
                    dst.longitude = p.longitude;
                }
                if ((p.review_count || 0) > (dst.review_count || 0)) {
                    dst.review_count = p.review_count;
                    dst.review_rating = p.review_rating;
                }
            });
        });
        return order.map(function (k) {
            var item = byKey[k];
            item.place.searches = item.searches.join(' · ');
            return item.place;
        });
    }

    function download(rows, fileBase, withSearch) {
        if (!rows.length) {
            toast('Nada para baixar');
            return;
        }
        var head = ['Empresa', 'Categoria', 'Telefone', 'WhatsApp', 'Site', 'E-mail', 'Nota', 'Avaliações', 'Bairro', 'Cidade', 'Endereço', 'Google Maps', 'Responsável', 'Horário', 'Situação', 'Observação', 'Retornar'];
        if (withSearch) head.push('Busca');
        var lines = [head.join(';')].concat(rows.map(function (p) {
            var wa = whatsapp(p.phone);
            var mark = markOf(placeKey(p));
            var hours = p.hours === 'Fechado' ? 'Fechado hoje' : (p.hours ? 'Hoje ' + p.hours : '');
            var cells = [p.title, p.category, p.phone, wa ? 'https://wa.me/' + wa : '', p.website, p.emails,
                p.review_rating ? rating(p.review_rating) : '', p.review_count || '', p.borough, p.city, p.address, p.link,
                p.owner || '', hours, statusLabel(mark.status), mark.note, mark.callbackOn ? dateBRShort(mark.callbackOn) : ''];
            if (withSearch) cells.push(p.searches || '');
            return cells.map(csvCell).join(';');
        }));
        var blob = new Blob(['﻿' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' });
        var a = document.createElement('a');
        a.href = URL.createObjectURL(blob);
        a.download = 'ifv-search-' + slug(fileBase) + '-' + new Date().toISOString().slice(0, 10) + '.csv';
        a.click();
        setTimeout(function () { URL.revokeObjectURL(a.href); }, 1000);
        toast(rows.length + ' empresas exportadas');
    }

    $('download').addEventListener('click', function () {
        if (!state.selected) return;
        download(forExport(filtered()), state.selected.Name, false);
    });
    $('liveDownload').addEventListener('click', function () {
        if (!state.selected) return;
        download(forExport(state.places), state.selected.Name, false);
    });

    $('bundle').addEventListener('click', function () {
        var jobs = state.jobs.filter(function (j) { return state.bundle[j.ID]; });
        if (jobs.length < 2) {
            toast('Marque duas buscas ou mais');
            return;
        }
        Promise.all(jobs.map(function (j) {
            return fetch('/api/v1/jobs/' + j.ID + '/places')
                .then(function (r) { return r.json(); })
                .then(function (places) { return { name: j.Name, places: places || [] }; });
        })).then(function (groups) {
            download(forExport(mergePlaces(groups)), 'juntas', true);
        }).catch(function () {
            toast('Não foi possível juntar as buscas');
        });
    });

    $('sortNota').addEventListener('click', function () {
        state.sort = state.sort === 'none' ? 'rating' : (state.sort === 'rating' ? 'reviews' : 'none');
        renderBoard(true);
    });

    function copyLines(lines, emptyMsg, okMsg) {
        if (!lines.length) {
            toast(emptyMsg);
            return;
        }
        navigator.clipboard.writeText(lines.join('\n')).then(function () {
            toast(lines.length + ' ' + okMsg);
        });
    }

    $('copyPhones').addEventListener('click', function () {
        var phones = forExport(filtered()).map(function (p) { return p.phone; }).filter(Boolean);
        copyLines(phones, 'Nenhum telefone para copiar', 'telefones copiados');
    });

    $('copyWhats').addEventListener('click', function () {
        var phones = forExport(filtered()).map(function (p) {
            return whatsapp(p.phone) ? p.phone : '';
        }).filter(Boolean);
        copyLines(phones, 'Nenhum WhatsApp para copiar', 'WhatsApp copiados');
    });

    // ---------- Ciclo ----------

    document.addEventListener('click', function (e) {
        var b = e.target.closest('[data-mark]');
        if (!b) return;
        var key = b.getAttribute('data-key');
        var want = b.getAttribute('data-mark');
        var mark = markOf(key);
        persistMark(key, mark.status === want ? '' : want, mark.note, mark.callbackOn, true);
    });

    document.addEventListener('input', function (e) {
        if (!e.target.classList || !e.target.classList.contains('mark-note')) return;
        var key = e.target.getAttribute('data-key');
        var mark = markOf(key);
        state.marks[key] = { status: mark.status, note: e.target.value, callbackOn: mark.callbackOn || '' };
    });

    document.addEventListener('focusout', function (e) {
        if (!e.target.classList || !e.target.classList.contains('mark-note')) return;
        var next = e.relatedTarget;
        if (next && next.getAttribute && next.getAttribute('data-key') === e.target.getAttribute('data-key') && (next.getAttribute('data-mark') || next.classList.contains('mark-date'))) return;
        var key = e.target.getAttribute('data-key');
        var note = e.target.value.trim();
        var mark = markOf(key);
        persistMark(key, mark.status, note, mark.callbackOn, false);
    });

    document.addEventListener('change', function (e) {
        if (!e.target.classList || !e.target.classList.contains('mark-date')) return;
        var key = e.target.getAttribute('data-key');
        var mark = markOf(key);
        persistMark(key, mark.status, mark.note, e.target.value, true);
    });

    updateQtyDesc();
    updateRange();
    loadMarks();
    loadJobs();

    setInterval(function () {
        loadJobs().then(function () {
            var j = state.selected;
            if (j && (j.Status === 'working' || j.Status === 'pending' || state.counts[j.ID] !== state.places.length)) loadPlaces(false);
        });
    }, 3000);
})();
