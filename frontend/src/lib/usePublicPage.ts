import { useQuery } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { direction, english, isLanguage, localeFor, pickLanguage, type Language, type Texts } from '@/lib/languages';
import { siteName } from '@/lib/site';
import { useSiteData } from '@/lib/useSite';

const stored = 'uptimehub-language';

// usePublicPage is for the pages that visitors see. It loads how they look and
// finds their language: the one that the admin set for everybody, else what the
// visitor chose here before, else the first of the browser's that we have.
export function usePublicPage(tab: 'status' | 'news') {
    const site = useSiteData();
    const [wanted, setWanted] = useState<readonly string[]>([]);
    const [chosen, setChosen] = useState<Language>();
    useEffect(() => {
        setWanted(navigator.languages ?? [navigator.language]);
        try {
            const before = localStorage.getItem(stored);
            if (isLanguage(before)) setChosen(before);
        } catch { /* a browser that keeps nothing */ }
    }, []);

    const everybody = site?.language;
    const fixed = isLanguage(everybody) ? everybody : undefined;
    const asked = fixed ?? chosen ?? pickLanguage(wanted);
    const { data: loaded } = useQuery<Texts>({
        queryKey: ['texts', asked],
        queryFn: () => import('@/lib/translations').then((m) => (asked === 'en' ? english : m.translations[asked])),
        enabled: asked !== 'en',
        staleTime: Infinity,
        refetchInterval: false,
        networkMode: 'always',
    });
    // English until the others are there, and when they can't be loaded
    const language: Language = loaded ? asked : 'en';
    const t = loaded ?? english;

    const title = site && `${siteName(site)} — ${t[tab]}`;
    useEffect(() => { if (title) document.title = title; }, [title]);
    useEffect(() => {
        document.documentElement.lang = language === 'zh' ? 'zh-Hans' : language;
        document.documentElement.dir = direction(language);
    }, [language]);

    const choose = (next: Language) => {
        setChosen(next);
        try {
            localStorage.setItem(stored, next);
        } catch { /* it holds until they leave */ }
    };
    // Without a choose, everybody gets the same language
    return { site, t, language, locale: localeFor(language, wanted), choose: site && !fixed ? choose : undefined };
}
