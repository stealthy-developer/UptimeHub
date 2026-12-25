import { useEffect } from 'react';

// useTitle names the browser tab. Next.js can put the title that was built into
// the page back a moment after ours, when the server has answered fast, so this
// one keeps watching.
export function useTitle(title?: string) {
    useEffect(() => {
        if (!title) return;
        const set = () => { if (document.title !== title) document.title = title; };
        set();
        const watch = new MutationObserver(set);
        watch.observe(document.head, { childList: true, subtree: true, characterData: true });
        return () => watch.disconnect();
    }, [title]);
}
