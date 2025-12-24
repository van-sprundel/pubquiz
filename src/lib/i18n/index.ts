import i18n from 'sveltekit-i18n';
import type { Config } from 'sveltekit-i18n';

const config: Config = {
	initLocale: 'nl',
	fallbackLocale: 'en',
	loaders: [
		{
			locale: 'en',
			key: '',
			loader: async () => (await import('./en.json')).default,
		},
		{
			locale: 'nl',
			key: '',
			loader: async () => (await import('./nl.json')).default,
		},
	],
};

export const {
	t,
	locale,
	locales,
	loading,
	loadTranslations,
	translations,
	setLocale,
	setRoute,
} = new i18n(config);

export const supportedLocales = [
	{ code: 'en', name: 'English' },
	{ code: 'nl', name: 'Nederlands' },
];
