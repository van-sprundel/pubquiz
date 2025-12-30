<script lang="ts">
    import { onMount } from "svelte";
    import { goto } from "$app/navigation";
    import { t } from "$lib/i18n";
    import LanguageSwitcher from "$lib/components/LanguageSwitcher.svelte";

    let mode = $state<"join" | "create">("join");
    let code = $state("");
    let teamName = $state("");
    let error = $state("");
    let loading = $state(false);

    onMount(() => {
        // Check if already joined
        const savedCode = localStorage.getItem("teamCode");
        if (savedCode) {
            goto("/play");
        }
    });

    async function handleJoin(e: Event) {
        e.preventDefault();
        error = "";
        loading = true;

        if (code.length !== 4 || !/^\d+$/.test(code)) {
            error = $t("home.invalidCode");
            loading = false;
            return;
        }

        // Validate code with server
        const response = await fetch("/api/validate-code", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ code }),
        });

        const data = await response.json();

        if (data.valid) {
            localStorage.setItem("teamCode", code);
            localStorage.setItem("teamName", data.teamName);
            goto("/play");
        } else {
            error = data.error || $t("home.invalidCode");
            loading = false;
        }
    }

    async function handleCreate(e: Event) {
        e.preventDefault();
        error = "";
        loading = true;

        const trimmedName = teamName.trim();
        if (!trimmedName) {
            error = $t("home.teamNameRequired");
            loading = false;
            return;
        }

        const response = await fetch("/api/create-team", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ name: trimmedName }),
        });

        const data = await response.json();

        if (data.success) {
            localStorage.setItem("teamCode", data.team.code);
            localStorage.setItem("teamName", data.team.name);
            goto("/play");
        } else {
            error = data.error || $t("home.createFailed");
            loading = false;
        }
    }

    function handleCodeInput(e: Event) {
        const input = e.target as HTMLInputElement;
        // Only allow digits
        input.value = input.value.replace(/\D/g, "").slice(0, 4);
        code = input.value;
    }

    function switchMode(newMode: "join" | "create") {
        mode = newMode;
        error = "";
    }
</script>

<div class="full-height">
    <div class="card" style="max-width: 400px; width: 100%;">
        <div class="flex justify-between items-center mb-2">
            <h1 class="text-center" style="margin-bottom: 0;">
                {$t("home.title")}
            </h1>
            <LanguageSwitcher />
        </div>

        <!-- Mode switcher tabs -->
        <div class="home-tabs mb-2">
            <button
                class="home-tab"
                class:active={mode === "join"}
                onclick={() => switchMode("join")}
                disabled={loading}
            >
                {$t("home.joinTab")}
            </button>
            <button
                class="home-tab"
                class:active={mode === "create"}
                onclick={() => switchMode("create")}
                disabled={loading}
            >
                {$t("home.createTab")}
            </button>
        </div>

        {#if mode === "join"}
            <p class="text-center text-muted mb-2">{$t("home.subtitle")}</p>

            <form onsubmit={handleJoin}>
                <div class="input-group">
                    <input
                        type="text"
                        class="code-input"
                        placeholder="0000"
                        maxlength="4"
                        value={code}
                        oninput={handleCodeInput}
                        style="margin: 0 auto; display: block;"
                        disabled={loading}
                    />
                </div>

                {#if error}
                    <p class="text-error text-center mb-2">{error}</p>
                {/if}

                <button
                    type="submit"
                    style="width: 100%;"
                    disabled={loading || code.length !== 4}
                >
                    {loading ? $t("home.joining") : $t("home.joinButton")}
                </button>
            </form>
        {:else}
            <p class="text-center text-muted mb-2">{$t("home.createSubtitle")}</p>

            <form onsubmit={handleCreate}>
                <div class="input-group">
                    <input
                        type="text"
                        placeholder={$t("home.teamNamePlaceholder")}
                        bind:value={teamName}
                        maxlength="50"
                        disabled={loading}
                    />
                </div>

                {#if error}
                    <p class="text-error text-center mb-2">{error}</p>
                {/if}

                <button
                    type="submit"
                    style="width: 100%;"
                    disabled={loading || !teamName.trim()}
                >
                    {loading ? $t("home.creating") : $t("home.createButton")}
                </button>
            </form>
        {/if}

        <p class="text-center text-muted mt-2" style="font-size: 0.875rem;">
            <a href="/admin" style="color: var(--text-muted);"
                >{$t("home.adminLink")}</a
            >
        </p>
    </div>
</div>
