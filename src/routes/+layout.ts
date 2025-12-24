import { loadTranslations } from '$lib/i18n';
import { browser } from '$app/environment';
import type { LayoutLoad } from './$types';

export const load: LayoutLoad = async ({ url }) => {
	const { pathname } = url;

	// Get locale from localStorage or default to 'nl'
	let initLocale = 'nl';
	if (browser) {
		const savedLocale = localStorage.getItem('locale');
		if (savedLocale) {
			initLocale = savedLocale;
		}
	}

	await loadTranslations(initLocale, pathname);

	return {};
};
