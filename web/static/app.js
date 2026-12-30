// Minimal client helpers for Pub Quiz (HTMX + SSE).
(() => {
	// 1. Player answer localStorage draft backup & dirty-state indicator.
	function initAnswerDraft(root) {
		const form = (root || document).querySelector("#answer-form");
		if (!form || form.dataset.draftBound === "1") return;
		form.dataset.draftBound = "1";

		const textarea = form.querySelector("textarea[name='text']");
		const submitBtn = form.querySelector("button[type='submit']");
		const statusEl = form.querySelector("#answer-status");
		const storageKey = form.dataset.draftKey;
		if (!textarea || !storageKey) return;

		let submitted = form.dataset.submitted || "";

		if (!submitted) {
			const saved = localStorage.getItem(storageKey);
			if (saved) {
				textarea.value = saved;
			}
		}

		function syncUI() {
			const val = textarea.value;
			if (submitBtn) {
				submitBtn.disabled = !val.trim();
			}
			const dirty = val !== submitted;
			if (dirty) {
				localStorage.setItem(storageKey, val);
			} else {
				localStorage.removeItem(storageKey);
			}
			if (statusEl) {
				const base = statusEl.dataset.baseText || "";
				if (submitted && dirty) {
					statusEl.innerHTML = `${escapeHTML(base)} <span style="color: var(--warning);">(${escapeHTML(statusEl.dataset.unsavedLabel || "")})</span>`;
				} else if (!submitted && val.length > 0) {
					statusEl.innerHTML = `<span style="color: var(--warning);">${escapeHTML(statusEl.dataset.draftLabel || "")}</span>`;
				} else {
					statusEl.textContent = base;
				}
			}
		}

		textarea.addEventListener("input", syncUI);
		form.addEventListener("htmx:afterRequest", (e) => {
			if (e.detail && e.detail.successful) {
				submitted = textarea.value;
				form.dataset.submitted = submitted;
				localStorage.removeItem(storageKey);
			}
		});

		syncUI();
	}

	function escapeHTML(str) {
		return str
			.replaceAll("&", "&amp;")
			.replaceAll("<", "&lt;")
			.replaceAll(">", "&gt;");
	}

	// 2. Display floating chat toasts: cap visible count and auto-fade after 10s.
	function scheduleChatToasts() {
		const stack = document.getElementById("display-chat-toasts");
		if (!stack) return;

		const toasts = Array.from(stack.querySelectorAll(".chat-toast"));
		while (toasts.length > 5) {
			const oldest = toasts.shift();
			oldest.remove();
		}

		toasts.forEach((toast) => {
			if (toast.dataset.timerBound === "1") return;
			toast.dataset.timerBound = "1";
			const delay = Number(toast.dataset.autoDismiss || 10000);
			setTimeout(() => {
				toast.classList.add("is-fading");
				setTimeout(() => toast.remove(), 400);
			}, delay);
		});
	}

	// Each event carries the card and the row to install when the card lands.
	async function playScoreboardReveals(layer) {
		if (layer.classList.contains("is-playing")) return;
		layer.classList.add("is-playing");
		try {
			while (layer.firstElementChild) {
				const hero = layer.firstElementChild;
				await revealScoreboardTeam(hero, layer);
				hero.remove();
			}
		} finally {
			layer.classList.remove("is-playing", "is-spotlit");
		}
	}

	async function revealScoreboardTeam(hero, layer) {
		const [revealedRow, podium] = hero.querySelector("template").content.children;
		const row = document.getElementById(revealedRow.id);
		if (!row?.classList.contains("is-concealed")) return;

		const animate = hero.animate && !window.matchMedia("(prefers-reduced-motion: reduce)").matches;
		row.scrollIntoView({ block: "nearest", inline: "nearest" });
		if (animate) {
			hero.hidden = false;
			layer.classList.add("is-spotlit");
			const arrival = hero.animate([
				{ opacity: 0, transform: "translateY(24px) scale(0.82)", easing: "cubic-bezier(0.2, 0.75, 0.3, 1.15)" },
				{ opacity: 1, transform: "none", offset: 0.25 },
				{ opacity: 1, transform: "none" },
			], 1650);
			await arrival.finished.catch(() => {});
			if (!row.isConnected || !hero.isConnected) return;

			row.scrollIntoView({ block: "nearest", inline: "nearest" });
			const from = hero.getBoundingClientRect();
			const to = row.getBoundingClientRect();
			const dx = to.left + to.width / 2 - (from.left + from.width / 2);
			const dy = to.top + to.height / 2 - (from.top + from.height / 2);
			const scale = Math.min(to.width / from.width, to.height / from.height);
			layer.classList.remove("is-spotlit");
			const flight = hero.animate([
				{ transform: "none" },
				{ transform: `translate(${dx}px, ${dy}px) scale(${scale})` },
			], { duration: 525, easing: "cubic-bezier(0.5, 0, 0.3, 1)", fill: "forwards" });
			await flight.finished.catch(() => {});
			if (!row.isConnected || !hero.isConnected) return;
			hero.hidden = true;
		}

		const scoreboard = row.closest(".scoreboard-display");
		row.replaceWith(revealedRow);
		if (animate) {
			const landing = revealedRow.animate([
				{ transform: "scale(0.98)", filter: "brightness(1.25)" },
				{ transform: "none", filter: "none" },
			], { duration: 420, easing: "ease-out" });
			if (podium) await landing.finished.catch(() => {});
		}
		if (podium && hero.isConnected) scoreboard.replaceWith(podium);
	}

	function clearScoreboardReveals() {
		const layer = document.getElementById("display-reveal-hero");
		if (!layer) return;
		layer.firstElementChild?.getAnimations?.().forEach(animation => animation.cancel());
		layer.replaceChildren();
		layer.classList.remove("is-spotlit");
	}

	// 2b. Display floating emoji reactions: random horizontal drift, auto-remove.
	function scheduleDisplayReactions() {
		const layer = document.getElementById("display-reactions");
		if (!layer) return;

		layer.querySelectorAll(".reaction-float").forEach((el) => {
			if (el.dataset.timerBound === "1") return;
			el.dataset.timerBound = "1";
			el.style.setProperty("--rx", `${10 + Math.random() * 80}%`);
			el.style.setProperty("--dx", `${(Math.random() - 0.5) * 120}px`);
			el.style.setProperty("--rot", `${(Math.random() - 0.5) * 30}deg`);
			const delay = Number(el.dataset.autoRemove || 2800);
			setTimeout(() => el.remove(), delay);
		});
	}

	// 3. Admin drag-and-drop question reordering (same round).
	let draggedEl = null;

	function initQuestionDnD(root) {
		const lists = (root || document).querySelectorAll(".question-list[data-round-id]");
		lists.forEach((list) => {
			if (list.dataset.dndBound === "1") return;
			list.dataset.dndBound = "1";

			list.addEventListener("dragstart", (e) => {
				const item = e.target.closest(".question-item");
				if (!item) return;
				draggedEl = item;
				item.classList.add("dragging");
				e.dataTransfer.effectAllowed = "move";
				e.dataTransfer.setData("text/plain", item.dataset.questionId || "");
			});

			list.addEventListener("dragover", (e) => {
				if (!draggedEl || draggedEl.parentElement !== list) return;
				e.preventDefault();
				const target = e.target.closest(".question-item");
				list.querySelectorAll(".drag-over").forEach((el) => el.classList.remove("drag-over"));
				if (target && target !== draggedEl) {
					target.classList.add("drag-over");
				}
			});

			list.addEventListener("dragleave", (e) => {
				const target = e.target.closest(".question-item");
				if (target) target.classList.remove("drag-over");
			});

			list.addEventListener("drop", async (e) => {
				if (!draggedEl || draggedEl.parentElement !== list) return;
				e.preventDefault();
				list.querySelectorAll(".drag-over").forEach((el) => el.classList.remove("drag-over"));

				const target = e.target.closest(".question-item");
				if (!target || target === draggedEl) return;

				const items = Array.from(list.querySelectorAll(".question-item"));
				const fromIdx = items.indexOf(draggedEl);
				const toIdx = items.indexOf(target);
				if (fromIdx < toIdx) {
					target.after(draggedEl);
				} else {
					target.before(draggedEl);
				}

				const orderedIds = Array.from(list.querySelectorAll(".question-item")).map((el, i) => {
					const numEl = el.querySelector(".question-number");
					if (numEl) numEl.textContent = `Q${i + 1}`;
					return Number(el.dataset.questionId);
				});

				const roundId = list.dataset.roundId;
				await fetch(`/admin/rounds/${roundId}/reorder`, {
					method: "POST",
					headers: { "Content-Type": "application/json" },
					body: JSON.stringify({ questionIds: orderedIds }),
				});
			});

			list.addEventListener("dragend", () => {
				if (draggedEl) draggedEl.classList.remove("dragging");
				list.querySelectorAll(".drag-over").forEach((el) => el.classList.remove("drag-over"));
				draggedEl = null;
			});
		});
	}

	// 4. SSE connection status for both /display and /play.
	let sseWasDisconnected = false;

	function setConnectionState(connected) {
		const dot = document.getElementById("connection-indicator");
		if (dot) {
			dot.classList.toggle("connected", connected);
		}
		const pill = document.getElementById("play-conn-pill");
		if (pill) {
			pill.classList.toggle("connected", connected);
			const textEl = pill.querySelector(".conn-pill-text");
			if (textEl) {
				textEl.textContent = connected
					? (pill.dataset.connectedLabel || "Connected")
					: (pill.dataset.reconnectingLabel || "Reconnecting...");
			}
		}
	}

	document.addEventListener("htmx:sseOpen", () => {
		setConnectionState(true);
		if (!sseWasDisconnected) return;
		sseWasDisconnected = false;
		// events missed while the stream was down leave htmx widgets stale
		document.querySelectorAll("[hx-get][hx-trigger*='sse:']").forEach((el) => {
			if (!window.htmx) return;
			if (!el.getAttribute("hx-get")) return;
			window.htmx.ajax("GET", el.getAttribute("hx-get"), {
				target: el,
				swap: el.getAttribute("hx-swap") || "innerHTML",
			});
		});
	});
	document.addEventListener("htmx:sseError", () => {
		sseWasDisconnected = true;
		setConnectionState(false);
	});

	function clearLocalAnswerDrafts(scope) {
		try {
			const keysToRemove = [];
			const suffix = scope && scope !== "all" ? `_${scope}` : null;
			for (let i = 0; i < localStorage.length; i++) {
				const k = localStorage.key(i);
				if (!k || !k.startsWith("answer_")) continue;
				if (!suffix || k.endsWith(suffix)) {
					keysToRemove.push(k);
				}
			}
			keysToRemove.forEach((k) => localStorage.removeItem(k));
		} catch {
			// Ignore storage errors.
		}
	}

	document.addEventListener("htmx:sseBeforeMessage", (e) => {
		if (e.detail?.type === "display-stage" && e.target.id === "display-main") {
			clearScoreboardReveals();
		}
	});

	document.addEventListener("htmx:sseMessage", (e) => {
		if (e.detail && e.detail.type === "chat-message") {
			requestAnimationFrame(scheduleChatToasts);
		}
		if (e.detail && e.detail.type === "display-reaction") {
			requestAnimationFrame(scheduleDisplayReactions);
		}
		if (e.detail?.type === "scoreboard-reveal" && e.target.id === "display-reveal-hero") {
			playScoreboardReveals(e.target);
		}
		if (e.detail && e.detail.type === "clear-drafts") {
			clearLocalAnswerDrafts((e.detail.data || "").trim());
		}
	});

	document.addEventListener("htmx:afterSwap", (e) => {
		const target = e.detail ? e.detail.target : document;
		initAnswerDraft(target);
		initQuestionDnD(target);
		scheduleChatToasts();
		scheduleDisplayReactions();
	});

	// 5. Copy team code button on /admin/teams.
	document.addEventListener("click", async (e) => {
		const btn = e.target.closest(".copy-code-btn");
		if (!btn) return;
		const code = btn.dataset.copyCode;
		if (!code || !navigator.clipboard) return;
		try {
			await navigator.clipboard.writeText(code);
			btn.classList.add("copied");
			setTimeout(() => btn.classList.remove("copied"), 1200);
		} catch {
			// Ignore clipboard permission errors.
		}
	});

	// 6. Keep play code input digits-only.
	document.addEventListener("input", (e) => {
		if (e.target && e.target.classList && e.target.classList.contains("code-input")) {
			e.target.value = e.target.value.replace(/\D/g, "").slice(0, 4);
		}
	});

	// 7. Keyboard shortcuts: Escape closes modal, Space triggers Reveal Next on scoreboard.
	document.addEventListener("keydown", (e) => {
		if (e.key === "Escape") {
			const modal = document.getElementById("modal-root");
			if (modal) modal.innerHTML = "";
			return;
		}
		if (e.code === "Space") {
			const tag = (e.target && e.target.tagName) || "";
			if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || tag === "BUTTON") {
				return;
			}
			let revealBtn = document.querySelector('[data-reveal-next="stage"]');
			if (!revealBtn) {
				const standingsPanel = document.querySelector('[data-sidebar-panel="standings"].is-open');
				if (standingsPanel) {
					revealBtn = standingsPanel.querySelector('[data-reveal-next="sidebar"]');
				}
			}
			if (revealBtn) {
				e.preventDefault();
				revealBtn.click();
			}
		}
	});

	// 7b. Host Dashboard interactive tabs (sidebar switcher, round tabs, question pill selection).
	function setSidebarPanel(panelName, persist) {
		const sidebar = document.getElementById("host-sidebar");
		if (!sidebar) return;
		if (!panelName) panelName = "standings";
		sidebar.querySelectorAll("[data-sidebar-tab]").forEach((btn) => {
			btn.classList.toggle("active", btn.dataset.sidebarTab === panelName);
		});
		sidebar.querySelectorAll("[data-sidebar-panel]").forEach((panel) => {
			panel.classList.toggle("is-open", panel.dataset.sidebarPanel === panelName);
		});
		if (persist) {
			try {
				sessionStorage.setItem("admin_sidebar_panel", panelName);
			} catch {
				// Ignore storage errors.
			}
		}
	}

	function initHostDashboard() {
		const sidebar = document.getElementById("host-sidebar");
		if (!sidebar) return;
		const params = new URLSearchParams(window.location.search);
		if (params.has("panel")) {
			setSidebarPanel(sidebar.dataset.initialPanel || "standings", true);
			return;
		}
		try {
			const saved = sessionStorage.getItem("admin_sidebar_panel");
			if (saved === "standings" || saved === "teams" || saved === "chat") {
				setSidebarPanel(saved, false);
			}
		} catch {
			// Ignore storage errors.
		}
	}

	document.addEventListener("click", (e) => {
		const sideTab = e.target.closest("[data-sidebar-tab]");
		if (sideTab) {
			setSidebarPanel(sideTab.dataset.sidebarTab, true);
			return;
		}
		const roundTab = e.target.closest("[data-round-tab]");
		if (roundTab) {
			const roundId = roundTab.dataset.roundTab;
			const picker = roundTab.closest(".host-picker-card");
			if (picker) {
				picker.querySelectorAll("[data-round-tab]").forEach((btn) => {
					const active = btn.dataset.roundTab === roundId;
					btn.classList.toggle("is-selected", active);
					btn.setAttribute("aria-selected", active ? "true" : "false");
				});
				picker.querySelectorAll("[data-round-panel]").forEach((panel) => {
					panel.classList.toggle("is-open", panel.dataset.roundPanel === roundId);
				});
			}
			return;
		}
		const qPill = e.target.closest("[data-q-pill]");
		if (qPill) {
			const picker = qPill.closest(".host-picker-card");
			if (picker) {
				picker.querySelectorAll("[data-q-pill]").forEach((btn) => {
					btn.classList.toggle("is-viewing", btn === qPill);
				});
			}
		}
	});

	// 8. On mobile tab resume, sync play stage only if server state actually changed.
	document.addEventListener("visibilitychange", () => {
		if (document.visibilityState === "visible") {
			const stageData = document.getElementById("play-stage-data");
			if (stageData && window.htmx) {
				const qid = stageData.dataset.questionId || "";
				const rid = stageData.dataset.roundId || "";
				const locked = stageData.dataset.locked || "false";
				window.htmx.ajax(
					"GET",
					`/play/sync?qid=${encodeURIComponent(qid)}&rid=${encodeURIComponent(rid)}&locked=${encodeURIComponent(locked)}`,
					{ target: "#play-stage", swap: "innerHTML" },
				);
			}
		}
	});

	// 9. Team avatar modal (photo upload + live webcam selfie with mobile fallback).
	let selfieStream = null;

	function stopSelfieStream() {
		if (selfieStream) {
			selfieStream.getTracks().forEach((tr) => tr.stop());
			selfieStream = null;
		}
		const video = document.getElementById("selfie-video");
		if (video) video.srcObject = null;
		const stage = document.getElementById("selfie-stage");
		if (stage) stage.style.display = "none";
		const actions = document.getElementById("avatar-picker-actions");
		if (actions) actions.style.display = "";
		const preview = document.getElementById("avatar-preview-wrap");
		if (preview) preview.style.display = "";
	}

	let createAvatarObjectURL = "";

	function isCreateTeamContext() {
		return !!document.getElementById("create-team-form");
	}

	function renderAvatarPreview(previewWrap, name, url) {
		const trimmed = (name || "").trim();
		if (url) {
			previewWrap.innerHTML = `<img src="${escapeHTML(url)}" alt="${escapeHTML(trimmed || "?")}" class="team-avatar xl" />`;
			return;
		}
		const words = trimmed.split(/\s+/).filter(Boolean);
		const initials = words.length > 1
			? (words[0][0] + words[1][0]).toUpperCase()
			: (words[0] ? words[0][0].toUpperCase() : "?");
		previewWrap.innerHTML = `<span class="team-avatar team-avatar-fallback xl" aria-hidden="true">${escapeHTML(initials)}</span>`;
	}

	function syncAvatarModalFromHeader() {
		const header = document.getElementById("team-header");
		const previewWrap = document.getElementById("avatar-preview-wrap");
		const removeBtn = document.getElementById("avatar-remove-btn");
		if (!header || !previewWrap) return;

		const url = header.dataset.avatarUrl || "";
		renderAvatarPreview(previewWrap, header.dataset.teamName || "?", url);
		if (removeBtn) removeBtn.style.display = url ? "" : "none";
	}

	function updateCreateAvatarPreview() {
		const form = document.getElementById("create-team-form");
		const previewWrap = document.getElementById("avatar-preview-wrap");
		if (!form || !previewWrap) return;
		const nameInput = form.querySelector("input[name='name']");
		renderAvatarPreview(previewWrap, nameInput ? nameInput.value : "", createAvatarObjectURL);
		const removeBtn = document.getElementById("avatar-remove-btn");
		if (removeBtn) removeBtn.style.display = createAvatarObjectURL ? "" : "none";
	}

	function openAvatarModal() {
		const modal = document.getElementById("avatar-modal");
		if (!modal) return;
		syncAvatarModalFromHeader();
		setAvatarFeedback("", "");
		stopSelfieStream();
		modal.style.display = "flex";
	}

	function closeAvatarModal() {
		stopSelfieStream();
		const modal = document.getElementById("avatar-modal");
		if (modal) modal.style.display = "none";
	}

	function setAvatarFeedback(statusText, errText) {
		const errEl = document.getElementById("avatar-error");
		const stEl = document.getElementById("avatar-status");
		if (errEl) {
			errEl.textContent = errText || "";
			errEl.style.display = errText ? "" : "none";
		}
		if (stEl) {
			stEl.textContent = statusText || "";
			stEl.style.display = statusText ? "" : "none";
		}
	}

	async function resizeImageToSquareBlob(fileOrVideo, isVideo) {
		const size = 512;
		const canvas = document.createElement("canvas");
		canvas.width = size;
		canvas.height = size;
		const ctx = canvas.getContext("2d");
		if (!ctx) return null;

		let sw, sh;
		if (isVideo) {
			sw = fileOrVideo.videoWidth;
			sh = fileOrVideo.videoHeight;
			if (!sw || !sh) return null;
			const side = Math.min(sw, sh);
			const sx = (sw - side) / 2;
			const sy = (sh - side) / 2;
			// Mirror selfie horizontally to match preview.
			ctx.translate(size, 0);
			ctx.scale(-1, 1);
			ctx.drawImage(fileOrVideo, sx, sy, side, side, 0, 0, size, size);
		} else {
			const bmp = await createImageBitmap(fileOrVideo);
			sw = bmp.width;
			sh = bmp.height;
			const side = Math.min(sw, sh);
			const sx = (sw - side) / 2;
			const sy = (sh - side) / 2;
			ctx.drawImage(bmp, sx, sy, side, side, 0, 0, size, size);
			bmp.close();
		}

		return new Promise((resolve) => canvas.toBlob(resolve, "image/jpeg", 0.86));
	}

	async function uploadAvatarBlob(blob, filename) {
		if (isCreateTeamContext()) {
			const input = document.getElementById("avatar-file-input");
			if (input) {
				const dt = new DataTransfer();
				dt.items.add(new File([blob], filename || "avatar.jpg", { type: blob.type || "image/jpeg" }));
				input.files = dt.files;
			}
			if (createAvatarObjectURL) URL.revokeObjectURL(createAvatarObjectURL);
			createAvatarObjectURL = URL.createObjectURL(blob);
			stopSelfieStream();
			setAvatarFeedback("", "");
			updateCreateAvatarPreview();
			return;
		}
		setAvatarFeedback("Uploading...", "");
		const fd = new FormData();
		fd.append("file", blob, filename || "avatar.jpg");

		try {
			const resp = await fetch("/play/avatar", { method: "POST", body: fd });
			if (!resp.ok) {
				const msg = (await resp.text()).trim() || "Upload failed";
				setAvatarFeedback("", msg);
				return;
			}
			const html = await resp.text();
			const header = document.getElementById("team-header");
			if (header) {
				header.outerHTML = html;
				if (window.htmx) window.htmx.process(document.getElementById("team-header"));
			}
			closeAvatarModal();
		} catch {
			setAvatarFeedback("", "Network error while uploading photo");
		}
	}

	async function handleAvatarFileSelected(file) {
		if (!file) return;
		let blobToSend = file;
		let filename = file.name || "avatar.jpg";
		try {
			if (typeof createImageBitmap === "function" && file.type !== "image/gif") {
				const resized = await resizeImageToSquareBlob(file, false);
				if (resized) {
					blobToSend = resized;
					filename = "avatar.jpg";
				}
			}
		} catch {
			// Fall back to original file.
		}
		await uploadAvatarBlob(blobToSend, filename);
	}

	document.addEventListener("click", async (e) => {
		if (e.target.closest("[data-open-avatar-modal]")) {
			openAvatarModal();
			return;
		}
		if (e.target.closest("[data-close-avatar-modal]") || e.target.id === "avatar-modal") {
			closeAvatarModal();
			return;
		}
		if (e.target.closest("#avatar-selfie-btn")) {
			setAvatarFeedback("", "");
			if (navigator.mediaDevices && navigator.mediaDevices.getUserMedia) {
				try {
					selfieStream = await navigator.mediaDevices.getUserMedia({
						video: { facingMode: "user", width: { ideal: 640 }, height: { ideal: 640 } },
						audio: false,
					});
					const video = document.getElementById("selfie-video");
					const stage = document.getElementById("selfie-stage");
					const actions = document.getElementById("avatar-picker-actions");
					const preview = document.getElementById("avatar-preview-wrap");
					if (video && stage) {
						video.srcObject = selfieStream;
						stage.style.display = "";
						if (actions) actions.style.display = "none";
						if (preview) preview.style.display = "none";
						return;
					}
				} catch {
					// Camera permission denied or unavailable -> fall back to native capture input.
				}
			}
			const captureInput = document.getElementById("avatar-capture-input");
			if (captureInput) captureInput.click();
			return;
		}
		if (e.target.closest("#selfie-cancel-btn")) {
			stopSelfieStream();
			return;
		}
		if (e.target.closest("#selfie-snap-btn")) {
			const video = document.getElementById("selfie-video");
			if (!video) return;
			const blob = await resizeImageToSquareBlob(video, true);
			stopSelfieStream();
			if (blob) {
				await uploadAvatarBlob(blob, "selfie.jpg");
			} else {
				setAvatarFeedback("", "Could not capture photo from camera");
			}
			return;
		}
		if (e.target.closest("#avatar-remove-btn")) {
			if (isCreateTeamContext()) {
				const input = document.getElementById("avatar-file-input");
				if (input) input.value = "";
				if (createAvatarObjectURL) URL.revokeObjectURL(createAvatarObjectURL);
				createAvatarObjectURL = "";
				updateCreateAvatarPreview();
				return;
			}
			setAvatarFeedback("Removing...", "");
			try {
				const resp = await fetch("/play/avatar", { method: "DELETE" });
				if (resp.ok) {
					const html = await resp.text();
					const header = document.getElementById("team-header");
					if (header) {
						header.outerHTML = html;
						if (window.htmx) window.htmx.process(document.getElementById("team-header"));
					}
					closeAvatarModal();
				}
			} catch {
				setAvatarFeedback("", "Could not remove photo");
			}
		}
	});

	document.addEventListener("change", (e) => {
		if (e.target && (e.target.id === "avatar-file-input" || e.target.id === "avatar-capture-input")) {
			const file = e.target.files && e.target.files[0];
			e.target.value = "";
			if (file) handleAvatarFileSelected(file);
		}
	});

	// Close avatar modal on Escape too.
	document.addEventListener("keydown", (e) => {
		if (e.key === "Escape") {
			closeAvatarModal();
		}
	});

	document.addEventListener("DOMContentLoaded", () => {
		initAnswerDraft(document);
		initQuestionDnD(document);
		scheduleChatToasts();
		scheduleDisplayReactions();
		initHostDashboard();

		const createForm = document.getElementById("create-team-form");
		if (createForm) {
			const nameInput = createForm.querySelector("input[name='name']");
			if (nameInput) nameInput.addEventListener("input", updateCreateAvatarPreview);
			updateCreateAvatarPreview();
		}
	});
})();
