'use client';

import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { getAdminServices, getNotificationChannels, createNotificationChannel, updateNotificationChannel, deleteNotificationChannel, testNotificationChannel, apiErrorMessage } from '@/lib/api';
import AlertLog from '@/components/AlertLog';
import ConfigFile from '@/components/ConfigFile';
import FireDrill from '@/components/FireDrill';
import ScopeFields from '@/components/ScopeFields';
import Unheard from '@/components/Unheard';
import { channelConfig, channelKinds, channelTarget, channelTypes } from '@/lib/channels';
import { hearsEverything, scopeFrom, scopeText } from '@/lib/scope';
import { useCanChange } from '@/lib/useMe';
import type { ChannelType, NotificationChannel, Service } from '@/types';
import { useState } from 'react';
import { Bell, Plus, Trash2, CheckCircle, AlertTriangle, Send, Pencil, X } from 'lucide-react';

export default function AlertsPage() {
    const queryClient = useQueryClient();
    const canChange = useCanChange();
    const [showForm, setShowForm] = useState(false);
    const [channelType, setChannelType] = useState<ChannelType>('email');
    const [editingChannel, setEditingChannel] = useState<NotificationChannel | null>(null);

    const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null);
    const onError = (err: unknown) => setMessage({ ok: false, text: apiErrorMessage(err) });

    const { data: channels, isLoading } = useQuery<NotificationChannel[]>({
        queryKey: ['admin-channels'],
        queryFn: () => getNotificationChannels().then((r) => r.data),
    });

    const { data: services } = useQuery<Service[]>({
        queryKey: ['admin-services'],
        queryFn: () => getAdminServices().then((r) => r.data),
    });

    const createMutation = useMutation({
        mutationFn: createNotificationChannel,
        onSuccess: () => {
            queryClient.invalidateQueries({ queryKey: ['admin-channels'] });
            setShowForm(false);
            setEditingChannel(null);
            setMessage(null);
        },
        onError,
    });

    const updateMutation = useMutation({
        mutationFn: ({ id, data }: { id: string; data: Record<string, unknown> }) => updateNotificationChannel(id, data),
        onSuccess: () => {
            queryClient.invalidateQueries({ queryKey: ['admin-channels'] });
            setShowForm(false);
            setEditingChannel(null);
            setMessage(null);
        },
        onError,
    });

    const deleteMutation = useMutation({
        mutationFn: deleteNotificationChannel,
        onSuccess: () => {
            queryClient.invalidateQueries({ queryKey: ['admin-channels'] });
        },
        onError,
    });

    const testMutation = useMutation({
        mutationFn: (channel: NotificationChannel) => testNotificationChannel(channel.id),
        onSuccess: (_, channel) => setMessage({ ok: true, text: `Sent a test alert to ${channel.name}.` }),
        onError,
    });

    const handleSubmit = (e: React.FormEvent<HTMLFormElement>) => {
        e.preventDefault();
        const formData = new FormData(e.currentTarget);
        const name = formData.get('name') as string;

        let config = channelConfig(channelType, formData);

        // When editing, keep settings this form doesn't show (such as webhook
        // headers). Hidden secrets come back masked and the server keeps them.
        if (editingChannel && editingChannel.type === channelType) {
            config = { ...editingChannel.config, ...config };
        }

        // Without the services, the form doesn't show what it hears about
        const scope = services?.length ? scopeFrom(formData) : {};
        if (!scope) {
            setMessage({ ok: false, text: 'Pick a group or a service, or let the channel hear about everything.' });
            return;
        }

        const payload = {
            ...scope,
            name,
            type: channelType,
            config,
            enabled: formData.get('enabled') === 'on',
        };

        if (editingChannel) {
            updateMutation.mutate({ id: editingChannel.id, data: payload });
        } else {
            createMutation.mutate(payload);
        }
    };

    const handleEdit = (channel: NotificationChannel) => {
        setEditingChannel(channel);
        setChannelType(channel.type);
        setShowForm(true);
        window.scrollTo({ top: 0, behavior: 'smooth' });
    };

    const handleNew = () => {
        setEditingChannel(null);
        setChannelType('email');
        setShowForm(true);
    };

    const kind = channelKinds[channelType];

    return (
        <div className="space-y-6 animate-fade-in">
            <div className="flex flex-wrap items-center justify-between gap-4">
                <div>
                    <h1 className="text-2xl font-bold text-white flex items-center gap-3">
                        <Bell className="w-7 h-7 text-brand-400" />
                        Alerting
                    </h1>
                    <p className="text-slate-400 mt-1">Configure notification channels for incidents</p>
                </div>
                {canChange && (
                    <button onClick={handleNew} className="btn-primary flex items-center gap-2">
                        <Plus className="w-4 h-4" />
                        New Channel
                    </button>
                )}
            </div>

            {message && (
                <div role="status" className={`text-sm rounded-xl px-4 py-3 border ${message.ok
                    ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-400'
                    : 'bg-red-500/10 border-red-500/30 text-red-400'}`}
                >
                    {message.text}
                </div>
            )}

            <Unheard link={false} />

            <ConfigFile />

            {/* Create Form */}
            {showForm && (
                <div className="glass-card p-6 animate-slide-up">
                    <div className="flex items-center justify-between mb-4">
                        <h3 className="text-lg font-semibold text-white">
                            {editingChannel ? 'Edit Channel' : 'New Channel'}
                        </h3>
                        <button 
                            onClick={() => { setShowForm(false); setEditingChannel(null); }} 
                            className="text-slate-400 hover:text-white transition-colors"
                            aria-label="Close"
                        >
                            <X className="w-5 h-5" />
                        </button>
                    </div>

                    <div className="flex flex-wrap gap-2 mb-4">
                        {channelTypes.map((t) => (
                            <button
                                key={t}
                                type="button"
                                onClick={() => setChannelType(t)}
                                disabled={editingChannel !== null}
                                className={`px-4 py-2 rounded-lg text-sm font-medium transition-colors ${channelType === t ? 'bg-brand-600 text-white' : 'bg-slate-800 text-slate-300 hover:text-white'
                                    } ${editingChannel !== null && channelType !== t ? 'opacity-50 cursor-not-allowed' : ''}`}
                            >
                                {channelKinds[t].label}
                            </button>
                        ))}
                    </div>
                    {kind.help && <p className="text-sm text-slate-400 mb-6">{kind.help}</p>}

                    <form key={editingChannel ? editingChannel.id : 'new-form'} onSubmit={handleSubmit} className="space-y-4">
                        <div className="flex flex-col md:flex-row md:items-start gap-4">
                            <div className="flex-1">
                                <label htmlFor="field-name" className="block text-sm font-medium text-slate-300 mb-1">Channel Name</label>
                                <input id="field-name" name="name" className="input-field" placeholder="My Team Alerts" defaultValue={editingChannel?.name} required />
                            </div>
                            <div className="flex items-center gap-3 md:mt-8">
                                <input id="enabled" name="enabled" type="checkbox" defaultChecked={editingChannel ? editingChannel.enabled : true} className="w-4 h-4 rounded border-slate-600 text-brand-500 focus:ring-brand-500" />
                                <label htmlFor="enabled" className="text-sm font-medium text-slate-300">Enabled for alerts</label>
                            </div>
                        </div>

                        <div key={channelType} className="grid grid-cols-1 md:grid-cols-2 gap-4">
                            {kind.fields.map((field) => {
                                const saved = editingChannel?.config?.[field.name];
                                return (
                                    <div key={field.name} className={kind.fields.length === 1 ? 'md:col-span-2' : ''}>
                                        <label htmlFor={`channel-${field.name}`} className="block text-sm font-medium text-slate-300 mb-1">
                                            {field.label}{field.optional && <span className="text-slate-500"> (optional)</span>}
                                        </label>
                                        <input
                                            id={`channel-${field.name}`}
                                            name={field.name}
                                            type={field.type === 'number' || field.type === 'password' ? field.type : 'text'}
                                            autoComplete="off"
                                            className="input-field"
                                            placeholder={field.placeholder}
                                            defaultValue={Array.isArray(saved) ? saved.join(', ') : saved ?? ''}
                                            required={!field.optional}
                                        />
                                        {(field.hint || (editingChannel && field.secret && saved)) && (
                                            <p className="text-xs text-slate-400 mt-1">
                                                {editingChannel && field.secret && saved ? 'The saved value is hidden. Leave it as is to keep it.' : field.hint}
                                            </p>
                                        )}
                                    </div>
                                );
                            })}
                        </div>

                        {services && services.length > 0 && <ScopeFields channel={editingChannel} services={services} />}

                        <div className="flex justify-end pt-4">
                            <button type="submit" className="btn-primary" disabled={createMutation.isPending || updateMutation.isPending}>
                                {createMutation.isPending || updateMutation.isPending ? 'Saving...' : 'Save Channel'}
                            </button>
                        </div>
                    </form>
                </div>
            )}

            {/* Channels List */}
            <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-6">
                {isLoading ? (
                    <div className="col-span-full h-32 flex items-center justify-center text-slate-400">Loading...</div>
                ) : channels?.map((channel) => (
                    <div key={channel.id} className="glass-card p-6 flex flex-col justify-between">
                        <div>
                            <div className="flex items-center justify-between mb-2">
                                <span className="text-xs px-2 py-1 rounded bg-slate-800 text-slate-300">
                                    {channelKinds[channel.type]?.label ?? channel.type}
                                </span>
                                {canChange && <div className="flex -mr-2">
                                    {channel.source !== 'file' && <button
                                        onClick={() => handleEdit(channel)}
                                        className="p-2 text-slate-400 hover:text-blue-400 transition-colors"
                                        title="Edit"
                                      >
                                          <Pencil className="w-4 h-4" />
                                      </button>}
                                    <button
                                        onClick={() => testMutation.mutate(channel)}
                                        disabled={testMutation.isPending}
                                        className="p-2 text-slate-400 hover:text-brand-400 transition-colors"
                                        title="Send a test alert"
                                    >
                                        <Send className="w-4 h-4" />
                                    </button>
                                    {channel.source !== 'file' && <button
                                        onClick={() => { if (confirm(`Delete ${channel.name}?`)) deleteMutation.mutate(channel.id); }}
                                        className="p-2 text-slate-400 hover:text-red-400 transition-colors"
                                        title="Delete"
                                    >
                                        <Trash2 className="w-4 h-4" />
                                    </button>}
                                </div>}
                            </div>
                            <h3 className="text-lg font-semibold text-white mb-1">{channel.name}</h3>
                            <div className="text-sm text-slate-400 truncate">
                                {channelTarget(channel.type, channel.config)}
                            </div>
                            {services && !hearsEverything(channel) && <Scope channel={channel} services={services} />}
                        </div>
                        <div className="mt-4 pt-4 border-t border-slate-700/50 flex items-center gap-2">
                            {channel.enabled ? (
                                <span className="flex items-center gap-2 text-xs text-brand-400">
                                    <CheckCircle className="w-3 h-3" /> Enabled
                                </span>
                            ) : (
                                <span className="flex items-center gap-2 text-xs text-slate-400">
                                    <AlertTriangle className="w-3 h-3" /> Disabled
                                </span>
                            )}
                            {channel.source === 'file' && <span className="ml-auto text-xs text-slate-500">Set up in the file</span>}
                        </div>
                    </div>
                ))}

                {!isLoading && channels?.length === 0 && (
                    <div className="col-span-full py-12 text-center text-slate-400 border border-dashed border-slate-800 rounded-xl">
                        No notification channels configured.
                    </div>
                )}
            </div>

            {canChange && <FireDrill channels={channels?.filter((c) => c.enabled) ?? []} />}

            <AlertLog />
        </div>
    );
}

// Scope says what a channel is for, when that isn't everything
function Scope({ channel, services }: { channel: NotificationChannel; services: Service[] }) {
    const { text, nothing } = scopeText(channel, services);
    return <p className={`text-sm mt-1 break-words ${nothing ? 'text-amber-400' : 'text-slate-400'}`}>{text}</p>;
}
