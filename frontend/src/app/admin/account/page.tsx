'use client';

import { useState } from 'react';
import { changeMyPassword, signOutOthers, apiErrorMessage } from '@/lib/api';
import { useMe } from '@/lib/useMe';
import { UserCog } from 'lucide-react';

export default function AccountPage() {
    const { data: me } = useMe();
    const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null);
    const [saving, setSaving] = useState(false);

    const run = async (work: () => Promise<unknown>, done: string, failed: string) => {
        setMessage(null);
        setSaving(true);
        try {
            await work();
            setMessage({ ok: true, text: done });
        } catch (err) {
            setMessage({ ok: false, text: apiErrorMessage(err, failed) });
        } finally {
            setSaving(false);
        }
    };

    const handleSubmit = async (e: React.FormEvent<HTMLFormElement>) => {
        e.preventDefault();
        const form = e.currentTarget;
        const data = new FormData(form);
        const current = String(data.get('current_password') || '');
        const next = String(data.get('new_password') || '');
        const confirm = String(data.get('confirm_password') || '');
        if (next !== confirm) {
            setMessage({ ok: false, text: 'The new passwords don’t match.' });
            return;
        }
        await run(async () => {
            await changeMyPassword(current, next);
            form.reset();
        }, 'Password changed. Your other sessions were signed out.', 'Could not change the password');
    };

    return (
        <div className="space-y-6 animate-fade-in max-w-xl">
            <div>
                <h1 className="text-2xl font-bold text-white flex items-center gap-3">
                    <UserCog className="w-7 h-7 text-brand-400" />
                    Account
                </h1>
                <p className="text-slate-400 mt-1 break-words">
                    {me?.name ? `${me.name}, ${me.email}` : me?.email}. {me?.role === 'viewer' ? 'You can look at everything here.' : 'You can change everything here.'}
                </p>
            </div>

            {message && (
                <div role="status" className={`text-sm rounded-xl px-4 py-3 border ${message.ok
                    ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-400'
                    : 'bg-red-500/10 border-red-500/30 text-red-400'}`}>
                    {message.text}
                </div>
            )}

            {me?.has_password && (
                <div className="glass-card p-6">
                    <h2 className="text-lg font-semibold text-white mb-4">Password</h2>
                    <form onSubmit={handleSubmit} className="space-y-4">
                        {/* Tells password managers whose password it is */}
                        <input type="email" name="username" autoComplete="username" value={me.email} readOnly hidden />
                        <div>
                            <label htmlFor="field-current-password" className="block text-sm font-medium text-slate-300 mb-1">Current password</label>
                            <input id="field-current-password" name="current_password" type="password" autoComplete="current-password" className="input-field" required />
                        </div>
                        <div>
                            <label htmlFor="field-new-password" className="block text-sm font-medium text-slate-300 mb-1">New password</label>
                            <input id="field-new-password" name="new_password" type="password" autoComplete="new-password" minLength={10} maxLength={72} className="input-field" required />
                            <p className="text-xs text-slate-500 mt-1">At least 10 characters.</p>
                        </div>
                        <div>
                            <label htmlFor="field-confirm-password" className="block text-sm font-medium text-slate-300 mb-1">Repeat new password</label>
                            <input id="field-confirm-password" name="confirm_password" type="password" autoComplete="new-password" minLength={10} maxLength={72} className="input-field" required />
                        </div>
                        <button type="submit" className="btn-primary" disabled={saving}>
                            {saving ? 'Saving...' : 'Change password'}
                        </button>
                    </form>
                </div>
            )}

            <div className="glass-card p-6">
                <h2 className="text-lg font-semibold text-white">Other sessions</h2>
                <p className="text-sm text-slate-400 mt-1 mb-4">
                    Signed in on a computer that you don’t use any more? This signs you out everywhere but here. API keys keep working.
                </p>
                <button
                    onClick={() => run(signOutOthers, 'You are signed out everywhere else.', 'Could not sign out the other sessions')}
                    className="btn-secondary"
                    disabled={saving}
                >
                    Sign out everywhere else
                </button>
            </div>
        </div>
    );
}
