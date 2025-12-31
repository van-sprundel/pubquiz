<script lang="ts">
    import type { Socket } from "socket.io-client";
    import { onDestroy, onMount } from "svelte";
    import { browser } from "$app/environment";
    import { goto } from "$app/navigation";
    import { t } from "$lib/i18n";
    import { createSocket } from "$lib/socket-client";
    import type {
        ClientToServerEvents,
        ServerToClientEvents,
    } from "$lib/socket-types";

    interface Team {
        id: number;
        name: string;
        code: string;
    }

    interface Question {
        id: number;
        round_id: number;
        text: string;
        max_points: number;
        order_num: number;
        status: "pending" | "active" | "closed";
        media_url: string | null;
        media_type: "image" | "video" | "audio" | null;
    }

    interface Round {
        id: number;
        name: string;
        order_num: number;
        questions: Question[];
    }

    interface Answer {
        id: number | null;
        question_id: number | null;
        team_id: number;
        team_name: string;
        text: string | null;
        points: number | null;
        grading: "correct" | "wrong" | "partial" | null;
    }

    interface ScoreboardEntry {
        team_id: number;
        team_name: string;
        total_points: number;
    }

    let socket: Socket<ServerToClientEvents, ClientToServerEvents> | null =
        null;
    let token = $state("");
    let activeTab = $state<"teams" | "rounds" | "live" | "scoreboard">(
        "teams",
    );

    // Data
    let teams = $state<Team[]>([]);
    let rounds = $state<Round[]>([]);
    let scoreboard = $state<ScoreboardEntry[]>([]);
    let currentAnswers = $state<Answer[]>([]);

    // Quiz state
    let activeQuestionId = $state<number | null>(null);
    let connectedTeams = $state<Set<number>>(new Set());
    let scoreboardVisible = $state(false);

    // Lookup maps for O(1) access
    let questionMap = $state<Map<number, Question>>(new Map());
    let roundMap = $state<Map<number, Round>>(new Map());

    // Forms
    let newTeamName = $state("");
    let newRoundName = $state("");
    let editingRoundId = $state<number | null>(null);
    let editingRoundName = $state("");

    // Question form
    let selectedRoundId = $state<number | null>(null);
    let newQuestionText = $state("");
    let newQuestionPoints = $state(1);

    // Drag and drop state
    let draggedQuestion = $state<{ id: number; roundId: number } | null>(null);
    let dragOverIndex = $state<number | null>(null);

    // Edit question modal state
    let editingQuestion = $state<Question | null>(null);
    let editQuestionText = $state("");
    let editQuestionPoints = $state(1);
    let editQuestionMediaUrl = $state<string | null>(null);
    let editQuestionMediaType = $state<"image" | "video" | "audio" | null>(
        null,
    );
    let uploadingMedia = $state(false);

    let adminPassword = $state("");

    // TODO if token expires redirect to login, dont keep alive i guess. this defeats the purpose of a JWT
    async function reAuthenticate(): Promise<boolean> {
        const savedPassword = localStorage.getItem("adminPassword");
        if (!savedPassword) return false;

        try {
            const response = await fetch("/api/admin/auth", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ password: savedPassword }),
            });
            const data = await response.json();
            if (data.success) {
                token = data.token;
                localStorage.setItem("adminToken", data.token);
                return true;
            }
        } catch (e) {
            console.error("Re-auth failed:", e);
        }
        return false;
    }

    onMount(async () => {
        if (!browser) return;

        const isAdmin = localStorage.getItem("isAdmin");
        const savedToken = localStorage.getItem("adminToken");
        const savedPassword = localStorage.getItem("adminPassword");

        if (isAdmin !== "true" || !savedToken || !savedPassword) {
            goto("/admin");
            return;
        }

        token = savedToken;
        adminPassword = savedPassword;

        // Test if token is still valid, re-authenticate if not
        try {
            const testResponse = await fetch("/api/admin/teams", {
                headers: { Authorization: `Bearer ${token}` },
            });
            if (testResponse.status === 401) {
                // Token expired (server restarted), try to re-authenticate
                const reAuthed = await reAuthenticate();
                if (!reAuthed) {
                    localStorage.removeItem("isAdmin");
                    localStorage.removeItem("adminToken");
                    localStorage.removeItem("adminPassword");
                    goto("/admin");
                    return;
                }
            }
        } catch (e) {
            console.error("Token validation failed:", e);
        }

        // Connect socket for real-time updates
        socket = createSocket();
        if (!socket) return;

        socket.on("connect", () => {
            socket?.emit("admin-auth", adminPassword, (success: boolean) => {
                if (!success) {
                    console.error("Socket admin auth failed");
                }
            });
        });

        socket.on("team-joined", (team) => {
            connectedTeams = new Set([...connectedTeams, team.id]);
        });

        socket.on("team-left", (teamId) => {
            connectedTeams = new Set(
                [...connectedTeams].filter((id) => id !== teamId),
            );
        });

        socket.on("answers-updated", async (questionId) => {
            if (activeQuestionId === questionId) {
                await loadAnswers(questionId);
            }
        });

        socket.on("team-name-updated", (team) => {
            // Update team name in the teams list
            const teamIndex = teams.findIndex((t) => t.id === team.id);
            if (teamIndex !== -1) {
                teams[teamIndex] = { ...teams[teamIndex], name: team.name };
            }
            // Also update in scoreboard
            const scoreboardIndex = scoreboard.findIndex(
                (s) => s.team_id === team.id,
            );
            if (scoreboardIndex !== -1) {
                scoreboard[scoreboardIndex] = {
                    ...scoreboard[scoreboardIndex],
                    team_name: team.name,
                };
            }
            // And in current answers
            const answerIndex = currentAnswers.findIndex(
                (a) => a.team_id === team.id,
            );
            if (answerIndex !== -1) {
                currentAnswers[answerIndex] = {
                    ...currentAnswers[answerIndex],
                    team_name: team.name,
                };
            }
        });

        // Load initial data
        await Promise.all([
            loadTeams(),
            loadRounds(),
            loadScoreboard(),
            loadQuizState(),
        ]);
    });

    onDestroy(() => {
        socket?.disconnect();
    });

    async function apiCall(endpoint: string, options: RequestInit = {}) {
        const response = await fetch(endpoint, {
            ...options,
            headers: {
                "Content-Type": "application/json",
                Authorization: `Bearer ${token}`,
                ...options.headers,
            },
        });
        return response.json();
    }

    async function loadTeams() {
        teams = await apiCall("/api/admin/teams");
    }

    async function loadRounds() {
        rounds = await apiCall("/api/admin/rounds");
        // Build lookup maps for O(1) access
        const newQuestionMap = new Map<number, Question>();
        const newRoundMap = new Map<number, Round>();
        for (const round of rounds) {
            newRoundMap.set(round.id, round);
            for (const question of round.questions) {
                newQuestionMap.set(question.id, question);
            }
        }
        questionMap = newQuestionMap;
        roundMap = newRoundMap;
    }

    async function loadScoreboard() {
        scoreboard = await apiCall("/api/admin/quiz?action=scoreboard");
    }

    async function loadQuizState() {
        const state = await apiCall("/api/admin/quiz");
        activeQuestionId = state.active_question_id;
    }

    async function loadAnswers(questionId: number) {
        currentAnswers = await apiCall(
            `/api/admin/quiz?action=answers&questionId=${questionId}`,
        );
    }

    // Team management
    async function addTeam() {
        if (!newTeamName.trim()) return;
        await apiCall("/api/admin/teams", {
            method: "POST",
            body: JSON.stringify({ name: newTeamName.trim() }),
        });
        newTeamName = "";
        await loadTeams();
    }

    async function removeTeam(id: number) {
        if (!confirm($t("admin.teams.confirmDelete"))) return;
        await apiCall("/api/admin/teams", {
            method: "DELETE",
            body: JSON.stringify({ id }),
        });
        await loadTeams();
    }

    // Round management
    async function addRound() {
        if (!newRoundName.trim()) return;
        await apiCall("/api/admin/rounds", {
            method: "POST",
            body: JSON.stringify({ name: newRoundName.trim() }),
        });
        newRoundName = "";
        await loadRounds();
    }

    async function saveRoundName() {
        if (!editingRoundId || !editingRoundName.trim()) return;
        await apiCall("/api/admin/rounds", {
            method: "PUT",
            body: JSON.stringify({
                id: editingRoundId,
                name: editingRoundName.trim(),
            }),
        });
        editingRoundId = null;
        editingRoundName = "";
        await loadRounds();
    }

    async function removeRound(id: number) {
        if (!confirm($t("admin.rounds.confirmDeleteRound"))) return;
        await apiCall("/api/admin/rounds", {
            method: "DELETE",
            body: JSON.stringify({ id }),
        });
        await loadRounds();
    }

    // Question management
    async function addQuestion() {
        if (!selectedRoundId || !newQuestionText.trim()) return;
        await apiCall("/api/admin/questions", {
            method: "POST",
            body: JSON.stringify({
                roundId: selectedRoundId,
                text: newQuestionText.trim(),
                maxPoints: newQuestionPoints,
            }),
        });
        newQuestionText = "";
        newQuestionPoints = 1;
        await loadRounds();
    }

    async function removeQuestion(id: number) {
        if (!confirm($t("admin.rounds.confirmDeleteQuestion"))) return;
        await apiCall("/api/admin/questions", {
            method: "DELETE",
            body: JSON.stringify({ id }),
        });
        await loadRounds();
    }

    // Edit question modal functions
    function openEditQuestion(question: Question) {
        editingQuestion = question;
        editQuestionText = question.text;
        editQuestionPoints = question.max_points;
        editQuestionMediaUrl = question.media_url;
        editQuestionMediaType = question.media_type;
    }

    function closeEditQuestion() {
        editingQuestion = null;
        editQuestionText = "";
        editQuestionPoints = 1;
        editQuestionMediaUrl = null;
        editQuestionMediaType = null;
    }

    async function saveEditQuestion() {
        if (!editingQuestion) return;

        await apiCall("/api/admin/questions", {
            method: "PUT",
            body: JSON.stringify({
                id: editingQuestion.id,
                text: editQuestionText,
                maxPoints: editQuestionPoints,
                mediaUrl: editQuestionMediaUrl,
                mediaType: editQuestionMediaType,
            }),
        });

        closeEditQuestion();
        await loadRounds();
    }

    async function handleMediaUpload(e: Event) {
        const input = e.target as HTMLInputElement;
        const file = input.files?.[0];
        if (!file) return;

        uploadingMedia = true;

        const formData = new FormData();
        formData.append("file", file);

        try {
            const response = await fetch("/api/admin/upload", {
                method: "POST",
                headers: {
                    Authorization: `Bearer ${token}`,
                },
                body: formData,
            });

            const data = await response.json();
            if (data.url) {
                editQuestionMediaUrl = data.url;
                editQuestionMediaType = data.mediaType;
            } else {
                alert(data.error || "Upload failed");
            }
        } catch (err) {
            console.error("Upload error:", err);
            alert("Upload failed");
        } finally {
            uploadingMedia = false;
            input.value = "";
        }
    }

    function removeMedia() {
        editQuestionMediaUrl = null;
        editQuestionMediaType = null;
    }

    // Drag and drop handlers
    function handleDragStart(
        e: DragEvent,
        questionId: number,
        roundId: number,
    ) {
        draggedQuestion = { id: questionId, roundId };
        if (e.dataTransfer) {
            e.dataTransfer.effectAllowed = "move";
        }
    }

    function handleDragOver(e: DragEvent, index: number, roundId: number) {
        e.preventDefault();
        // Only allow dropping in the same round
        if (draggedQuestion && draggedQuestion.roundId === roundId) {
            dragOverIndex = index;
        }
    }

    function handleDragLeave() {
        dragOverIndex = null;
    }

    async function handleDrop(e: DragEvent, targetIndex: number, round: Round) {
        e.preventDefault();
        if (!draggedQuestion || draggedQuestion.roundId !== round.id) {
            draggedQuestion = null;
            dragOverIndex = null;
            return;
        }

        const sourceIndex = round.questions.findIndex(
            (q) => q.id === draggedQuestion!.id,
        );
        if (sourceIndex === -1 || sourceIndex === targetIndex) {
            draggedQuestion = null;
            dragOverIndex = null;
            return;
        }

        // Reorder questions locally first for instant feedback
        const questions = [...round.questions];
        const [removed] = questions.splice(sourceIndex, 1);
        questions.splice(targetIndex, 0, removed);

        // Update round in state
        const roundIndex = rounds.findIndex((r) => r.id === round.id);
        if (roundIndex !== -1) {
            rounds[roundIndex] = { ...rounds[roundIndex], questions };
        }

        // Send to server
        await apiCall("/api/admin/questions", {
            method: "PUT",
            body: JSON.stringify({
                action: "reorder",
                roundId: round.id,
                questionIds: questions.map((q) => q.id),
            }),
        });

        draggedQuestion = null;
        dragOverIndex = null;
    }

    function handleDragEnd() {
        draggedQuestion = null;
        dragOverIndex = null;
    }

    // Quiz control
    async function startQuestion(questionId: number) {
        await apiCall("/api/admin/quiz", {
            method: "POST",
            body: JSON.stringify({ action: "start-question", questionId }),
        });
        // Also emit socket event for immediate broadcast
        socket?.emit("admin-start-question", questionId);
        activeQuestionId = questionId;
        await loadAnswers(questionId);
        await loadRounds();
    }

    async function closeQuestion(questionId: number) {
        await apiCall("/api/admin/quiz", {
            method: "POST",
            body: JSON.stringify({ action: "close-question", questionId }),
        });
        // Also emit socket event for immediate broadcast
        socket?.emit("admin-close-question", questionId);
        await loadRounds();
    }

    async function endQuiz() {
        await apiCall("/api/admin/quiz", {
            method: "POST",
            body: JSON.stringify({ action: "end-quiz" }),
        });
        // Also emit socket event for immediate broadcast
        socket?.emit("admin-end-quiz");
        activeQuestionId = null;
        await loadRounds();
    }

    async function resetQuiz() {
        if (!confirm($t("admin.live.confirmReset"))) return;
        await apiCall("/api/admin/quiz", {
            method: "POST",
            body: JSON.stringify({ action: "reset-quiz" }),
        });
        activeQuestionId = null;
        scoreboardVisible = false;
        await Promise.all([loadRounds(), loadScoreboard()]);
    }

    async function toggleScoreboard() {
        const newVisible = !scoreboardVisible;

        socket?.emit("scoreboard-reveal-reset");

        await apiCall("/api/admin/quiz", {
            method: "POST",
            body: JSON.stringify({
                action: "toggle-scoreboard",
                visible: newVisible,
            }),
        });
        // Also emit socket event for immediate broadcast
        socket?.emit("admin-toggle-scoreboard", newVisible);
        scoreboardVisible = newVisible;
    }

    // Grading
    async function gradeAnswer(
        answerId: number,
        grading: "correct" | "wrong" | "partial",
        points: number,
    ) {
        await apiCall("/api/admin/quiz", {
            method: "POST",
            body: JSON.stringify({
                action: "grade-answer",
                answerId,
                grading,
                points,
            }),
        });
        if (activeQuestionId) {
            await loadAnswers(activeQuestionId);
        }
        await loadScoreboard();
    }

    function logout() {
        localStorage.removeItem("isAdmin");
        localStorage.removeItem("adminToken");
        localStorage.removeItem("adminPassword");
        socket?.disconnect();
        goto("/admin");
    }

    function getActiveQuestion(): Question | null {
        if (!activeQuestionId) return null;
        return questionMap.get(activeQuestionId) || null;
    }

    function getActiveRound(): Round | null {
        const question = getActiveQuestion();
        if (!question) return null;
        return roundMap.get(question.round_id) || null;
    }

    function getQuestionIndex(questionId: number): number {
        const question = questionMap.get(questionId);
        if (!question) return -1;
        const round = roundMap.get(question.round_id);
        if (!round) return -1;
        return round.questions.findIndex((q) => q.id === questionId);
    }
</script>

<div class="container">
    <div class="flex justify-between items-center mb-2">
        <h1>{$t("admin.dashboard.title")}</h1>
        <div class="flex gap-sm">
            <a href="/display" target="_blank" class="button small accent"
                >{$t("admin.scoreboard.openExternal")}</a
            >
            <button class="small secondary" onclick={logout}
                >{$t("admin.dashboard.logout")}</button
            >
        </div>
    </div>

    <div class="tabs">
        <button
            class="tab"
            class:active={activeTab === "teams"}
            onclick={() => {
                activeTab = "teams";
            }}
        >
            {$t("admin.dashboard.tabs.teams")} ({teams.length})
        </button>
        <button
            class="tab"
            class:active={activeTab === "rounds"}
            onclick={() => {
                activeTab = "rounds";
            }}
        >
            {$t("admin.dashboard.tabs.rounds")}
        </button>
        <button
            class="tab"
            class:active={activeTab === "live"}
            onclick={() => {
                activeTab = "live";
            }}
        >
            {$t("admin.dashboard.tabs.live")}
        </button>
        <button
            class="tab"
            class:active={activeTab === "scoreboard"}
            onclick={() => {
                activeTab = "scoreboard";
            }}
        >
            {$t("admin.dashboard.tabs.scoreboard")}
        </button>
    </div>

    {#if activeTab === "teams"}
        <div class="card">
            <h2>{$t("admin.teams.addTitle")}</h2>
            <div class="flex gap-sm">
                <input
                    type="text"
                    placeholder={$t("admin.teams.teamNamePlaceholder")}
                    bind:value={newTeamName}
                    onkeydown={(e) => e.key === "Enter" && addTeam()}
                />
                <button onclick={addTeam}>{$t("common.add")}</button>
            </div>
        </div>

        <div class="card">
            <h2>{$t("admin.dashboard.tabs.teams")}</h2>
            {#if teams.length === 0}
                <p class="text-muted">{$t("admin.teams.noTeams")}</p>
            {:else}
                <div class="answer-grid">
                    {#each teams as team}
                        <div class="answer-item">
                            <div class="team-name">
                                {team.name}
                                {#if connectedTeams.has(team.id)}
                                    <span
                                        class="status-dot connected"
                                        title={$t("admin.teams.connected")}
                                    ></span>
                                {/if}
                            </div>
                            <div
                                class="answer-text"
                                style="font-family: monospace; font-size: 1.25rem;"
                            >
                                {$t("admin.teams.code")}: {team.code}
                            </div>
                            <div class="grading-buttons">
                                <button
                                    class="small danger"
                                    onclick={() => removeTeam(team.id)}
                                    >{$t("common.delete")}</button
                                >
                            </div>
                        </div>
                    {/each}
                </div>
            {/if}
        </div>
    {/if}

    {#if activeTab === "rounds"}
        <div class="card">
            <h2>{$t("admin.rounds.addTitle")}</h2>
            <div class="flex gap-sm">
                <input
                    type="text"
                    placeholder={$t("admin.rounds.roundNamePlaceholder")}
                    bind:value={newRoundName}
                    onkeydown={(e) => e.key === "Enter" && addRound()}
                />
                <button onclick={addRound}
                    >{$t("admin.rounds.addButton")}</button
                >
            </div>
        </div>

        {#if rounds.length > 0}
            <div class="card">
                <h2>{$t("admin.rounds.addQuestionTitle")}</h2>
                <div class="input-group">
                    <label for="round-select"
                        >{$t("admin.rounds.selectRound")}</label
                    >
                    <select id="round-select" bind:value={selectedRoundId}>
                        <option value={null}
                            >{$t("admin.rounds.selectRoundPlaceholder")}</option
                        >
                        {#each rounds as round}
                            <option value={round.id}>{round.name}</option>
                        {/each}
                    </select>
                </div>
                <div class="flex gap-sm">
                    <input
                        type="text"
                        placeholder={$t("admin.rounds.questionPlaceholder")}
                        bind:value={newQuestionText}
                        style="flex: 1;"
                    />
                    <input
                        type="number"
                        min="0.5"
                        max="10"
                        step="0.5"
                        bind:value={newQuestionPoints}
                        style="width: 80px;"
                        title={$t("common.points")}
                    />
                    <button onclick={addQuestion} disabled={!selectedRoundId}
                        >{$t("common.add")}</button
                    >
                </div>
            </div>
        {/if}

        {#each rounds as round}
            <div class="card">
                <div class="flex justify-between items-center mb-1">
                    {#if editingRoundId === round.id}
                        <div class="flex gap-sm" style="flex: 1;">
                            <input
                                type="text"
                                bind:value={editingRoundName}
                                onkeydown={(e) =>
                                    e.key === "Enter" && saveRoundName()}
                            />
                            <button class="small" onclick={saveRoundName}
                                >{$t("common.save")}</button
                            >
                            <button
                                class="small secondary"
                                onclick={() => {
                                    editingRoundId = null;
                                }}>{$t("common.cancel")}</button
                            >
                        </div>
                    {:else}
                        <h3>{round.name}</h3>
                        <div class="flex gap-sm">
                            <button
                                class="small secondary"
                                onclick={() => {
                                    editingRoundId = round.id;
                                    editingRoundName = round.name;
                                }}
                            >
                                {$t("common.edit")}
                            </button>
                            <button
                                class="small danger"
                                onclick={() => removeRound(round.id)}
                                >{$t("common.delete")}</button
                            >
                        </div>
                    {/if}
                </div>

                {#if round.questions.length === 0}
                    <p class="text-muted">{$t("admin.rounds.noQuestions")}</p>
                {:else}
                    <div class="question-list" role="list">
                        {#each round.questions as question, i}
                            <div
                                class="question-item"
                                class:dragging={draggedQuestion?.id ===
                                    question.id}
                                class:drag-over={dragOverIndex === i &&
                                    draggedQuestion?.roundId === round.id}
                                draggable="true"
                                role="listitem"
                                ondragstart={(e) =>
                                    handleDragStart(e, question.id, round.id)}
                                ondragover={(e) =>
                                    handleDragOver(e, i, round.id)}
                                ondragleave={handleDragLeave}
                                ondrop={(e) => handleDrop(e, i, round)}
                                ondragend={handleDragEnd}
                            >
                                <span
                                    class="drag-handle"
                                    title={$t("admin.rounds.dragToReorder")}
                                    >⋮⋮</span
                                >
                                <div class="question-number">
                                    Q{i + 1}
                                </div>
                                <div class="question-text">
                                    {question.text}
                                    <span class="text-muted"
                                        >({question.max_points}
                                        {$t("common.points")})</span
                                    >
                                    {#if question.media_url}
                                        <span
                                            class="media-badge"
                                            title={$t("admin.rounds.hasMedia")}
                                        >
                                            {#if question.media_type === "image"}📷{:else if question.media_type === "video"}🎬{:else if question.media_type === "audio"}🎵{/if}
                                        </span>
                                    {/if}
                                </div>
                                <div class="question-actions">
                                    <span class="badge {question.status}"
                                        >{$t(
                                            `admin.status.${question.status}`,
                                        )}</span
                                    >
                                    <button
                                        class="small secondary"
                                        onclick={() =>
                                            openEditQuestion(question)}
                                        title={$t("common.edit")}>✎</button
                                    >
                                    <button
                                        class="small danger"
                                        onclick={() =>
                                            removeQuestion(question.id)}
                                        >×</button
                                    >
                                </div>
                            </div>
                        {/each}
                    </div>
                {/if}
            </div>
        {/each}
    {/if}

    {#if activeTab === "live"}
        <div class="card">
            <h2>{$t("admin.live.quizControl")}</h2>

            {#if activeQuestionId}
                {@const activeQuestion = getActiveQuestion()}
                {@const activeRound = getActiveRound()}
                <div class="mb-2">
                    <p class="text-muted mb-1">
                        {$t("admin.live.currentlyActive")}
                    </p>
                    <p style="font-size: 1.25rem;">
                        <strong>{activeRound?.name}</strong> - Q{getQuestionIndex(
                            activeQuestionId!,
                        ) + 1}
                    </p>
                    <p>{activeQuestion?.text}</p>
                    <p class="text-muted">
                        ({activeQuestion?.max_points}
                        {$t("common.points_plural")})
                    </p>
                </div>

                <div class="flex flex-wrap gap-sm mb-2">
                    {#if activeQuestion?.status === "active"}
                        <button
                            class="warning"
                            onclick={() => closeQuestion(activeQuestionId!)}
                        >
                            {$t("admin.live.closeQuestion")}
                        </button>
                    {/if}
                    <button class="danger" onclick={endQuiz}
                        >{$t("admin.live.clearScreen")}</button
                    >
                    <button
                        class={scoreboardVisible ? "secondary" : "accent"}
                        onclick={toggleScoreboard}
                    >
                        {scoreboardVisible
                            ? $t("admin.live.hideScoreboard")
                            : $t("admin.live.showScoreboard")}
                    </button>
                    <button class="small secondary" onclick={resetQuiz}
                        >{$t("admin.live.resetQuiz")}</button
                    >
                </div>
            {:else}
                <p class="text-muted mb-1">
                    {$t("admin.live.noActiveQuestion")}
                </p>
                <div class="flex flex-wrap gap-sm mb-2">
                    <button class="small secondary" onclick={resetQuiz}
                        >{$t("admin.live.resetQuiz")}</button
                    >
                </div>
            {/if}
        </div>

        <div class="card">
            <h2>{$t("admin.live.selectQuestion")}</h2>
            {#each rounds as round}
                <h3 class="mt-2">{round.name}</h3>
                <div class="flex flex-wrap gap-sm mt-1">
                    {#each round.questions as question, i}
                        <button
                            class="small {question.status === 'closed'
                                ? 'secondary'
                                : ''}"
                            class:success={question.id === activeQuestionId}
                            onclick={() => startQuestion(question.id)}
                            disabled={question.id === activeQuestionId &&
                                question.status === "active"}
                        >
                            Q{i + 1}
                            {#if question.status === "closed"}
                                ✓
                            {/if}
                        </button>
                    {/each}
                </div>
            {/each}
        </div>

        {#if activeQuestionId}
            <div class="card">
                <div class="flex justify-between items-center">
                    <h2>{$t("admin.live.answers")}</h2>
                    <button
                        class="small secondary"
                        onclick={() => loadAnswers(activeQuestionId!)}
                    >
                        {$t("common.refresh")}
                    </button>
                </div>

                {#if currentAnswers.length === 0}
                    <p class="text-muted">{$t("admin.live.noTeamsYet")}</p>
                {:else}
                    {@const activeQuestion = getActiveQuestion()}
                    <div class="answers-compact-grid mt-1">
                        {#each currentAnswers as answer}
                            {@const hasAnswered = answer.id !== null}
                            <div
                                class="answer-card"
                                class:no-answer={!hasAnswered}
                                class:graded={answer.grading !== null}
                            >
                                <div class="answer-card-header">
                                    <span class="answer-card-team"
                                        >{answer.team_name}</span
                                    >
                                    {#if answer.grading === "correct"}
                                        <span class="grading-badge correct"
                                            >✓</span
                                        >
                                    {:else if answer.grading === "wrong"}
                                        <span class="grading-badge wrong"
                                            >✗</span
                                        >
                                    {:else if answer.grading === "partial"}
                                        <span class="grading-badge partial"
                                            >{answer.points}</span
                                        >
                                    {/if}
                                </div>
                                <div class="answer-card-text">
                                    {#if hasAnswered}
                                        {answer.text || $t("admin.live.empty")}
                                    {:else}
                                        <span class="text-muted"
                                            >{$t("admin.live.waiting")}</span
                                        >
                                    {/if}
                                </div>
                                <div class="answer-card-actions">
                                    <button
                                        class="grade-btn {answer.grading ===
                                        'correct'
                                            ? 'active-correct'
                                            : ''}"
                                        onclick={() =>
                                            gradeAnswer(
                                                answer.id!,
                                                "correct",
                                                activeQuestion?.max_points || 1,
                                            )}
                                        title={$t("admin.live.correct")}
                                        disabled={!hasAnswered}
                                    >
                                        ✓
                                    </button>
                                    <button
                                        class="grade-btn {answer.grading ===
                                        'wrong'
                                            ? 'active-wrong'
                                            : ''}"
                                        onclick={() =>
                                            gradeAnswer(answer.id!, "wrong", 0)}
                                        title={$t("admin.live.wrong")}
                                        disabled={!hasAnswered}
                                    >
                                        ✗
                                    </button>
                                    <input
                                        type="number"
                                        class="grade-points"
                                        min="0"
                                        max={activeQuestion?.max_points || 5}
                                        step="0.5"
                                        value={answer.points ?? ""}
                                        placeholder={$t("common.points")}
                                        disabled={!hasAnswered}
                                        onchange={(e) => {
                                            const pts = parseFloat(
                                                (e.target as HTMLInputElement)
                                                    .value,
                                            );
                                            if (!isNaN(pts)) {
                                                gradeAnswer(
                                                    answer.id!,
                                                    "partial",
                                                    pts,
                                                );
                                            }
                                        }}
                                    />
                                </div>
                            </div>
                        {/each}
                    </div>
                {/if}
            </div>
        {/if}
    {/if}

    {#if activeTab === "scoreboard"}
        <div class="card">
            <div class="flex justify-between items-center">
                <h2>{$t("admin.scoreboard.title")}</h2>
            </div>

            <!-- Reveal Controls -->
            <div class="flex gap-sm mt-1">
                <button
                    class={`small ${scoreboardVisible ? "secondary" : "accent"}`}
                    onclick={toggleScoreboard}
                >
                    {scoreboardVisible
                        ? $t("admin.live.hideScoreboard")
                        : $t("admin.live.showScoreboard")}
                </button>
            </div>
            <div class="flex gap-sm mt-1">
                <button
                    class="small"
                    onclick={() => socket?.emit("scoreboard-reveal-next")}
                >
                    {$t("scoreboard.revealNext")}
                </button>
                <button
                    class="small secondary"
                    onclick={() => socket?.emit("scoreboard-reveal-all")}
                >
                    {$t("scoreboard.revealAll")}
                </button>
                <button
                    class="small secondary"
                    onclick={() => socket?.emit("scoreboard-reveal-reset")}
                >
                    {$t("scoreboard.reset")}
                </button>
            </div>

            {#if scoreboard.length === 0}
                <p class="text-muted">{$t("admin.scoreboard.noScores")}</p>
            {:else}
                <div class="scoreboard mt-1">
                    {#each scoreboard as entry, i}
                        <div class="scoreboard-row">
                            <span class="rank">#{i + 1}</span>
                            <span class="team">{entry.team_name}</span>
                            <span class="points"
                                >{entry.total_points}
                                {$t("common.points")}</span
                            >
                        </div>
                    {/each}
                </div>
            {/if}
        </div>
    {/if}
</div>

<!-- Edit Question Modal -->
{#if editingQuestion}
    <div
        class="modal-overlay"
        onclick={closeEditQuestion}
        onkeydown={(e) => e.key === "Escape" && closeEditQuestion()}
        role="dialog"
        aria-modal="true"
        tabindex="-1"
    >
        <div
            class="modal"
            onclick={(e) => e.stopPropagation()}
            onkeydown={(e) => e.stopPropagation()}
            role="document"
        >
            <div class="modal-header">
                <h2>{$t("admin.rounds.editQuestion")}</h2>
                <button class="small secondary" onclick={closeEditQuestion}
                    >×</button
                >
            </div>

            <div class="modal-body">
                <div class="input-group">
                    <label for="edit-question-text"
                        >{$t("admin.rounds.questionPlaceholder")}</label
                    >
                    <textarea
                        id="edit-question-text"
                        bind:value={editQuestionText}
                        rows="3"
                    ></textarea>
                </div>

                <div class="input-group">
                    <label for="edit-question-points"
                        >{$t("common.points")}</label
                    >
                    <input
                        id="edit-question-points"
                        type="number"
                        min="0.5"
                        max="10"
                        step="0.5"
                        bind:value={editQuestionPoints}
                    />
                </div>

                <div class="input-group">
                    <span class="input-label">{$t("admin.rounds.media")}</span>

                    {#if editQuestionMediaUrl}
                        <div class="media-preview">
                            {#if editQuestionMediaType === "image"}
                                <img
                                    src={editQuestionMediaUrl}
                                    alt="Question media"
                                />
                            {:else if editQuestionMediaType === "video"}
                                <video src={editQuestionMediaUrl} controls
                                ></video>
                            {:else if editQuestionMediaType === "audio"}
                                <audio src={editQuestionMediaUrl} controls
                                ></audio>
                            {/if}
                            <button
                                class="small danger mt-1"
                                onclick={removeMedia}
                            >
                                {$t("admin.rounds.removeMedia")}
                            </button>
                        </div>
                    {:else}
                        <div class="upload-area">
                            <input
                                type="file"
                                accept="image/*,video/*,audio/*"
                                onchange={handleMediaUpload}
                                disabled={uploadingMedia}
                                id="media-upload"
                            />
                            <label for="media-upload" class="upload-label">
                                {uploadingMedia
                                    ? $t("admin.rounds.uploading")
                                    : $t("admin.rounds.uploadMedia")}
                            </label>
                        </div>
                    {/if}
                </div>
            </div>

            <div class="modal-footer">
                <button class="secondary" onclick={closeEditQuestion}
                    >{$t("common.cancel")}</button
                >
                <button onclick={saveEditQuestion}
                    >{$t("admin.rounds.saveChanges")}</button
                >
            </div>
        </div>
    </div>
{/if}
