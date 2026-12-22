import type { ChannelType } from '@/types';

// What the form asks for each type of alert channel. The names are the keys
// of the channel's config in the API.
export interface ChannelField {
    name: string;
    label: string;
    placeholder?: string;
    hint?: string;
    type?: 'text' | 'number' | 'password' | 'list'; // a list is typed with commas
    secret?: boolean; // the API only returns a mask
    optional?: boolean;
}

export interface ChannelKind {
    label: string;
    help?: string; // where to get what the fields ask for
    fields: ChannelField[];
}

export const channelKinds: Record<ChannelType, ChannelKind> = {
    email: {
        label: 'Email',
        fields: [
            { name: 'host', label: 'SMTP Host', placeholder: 'smtp.gmail.com' },
            { name: 'port', label: 'SMTP Port', placeholder: '587', type: 'number' },
            { name: 'user', label: 'Username', placeholder: 'user@example.com', optional: true },
            { name: 'password', label: 'Password', type: 'password', secret: true, optional: true },
            { name: 'from', label: 'From Email', placeholder: 'alerts@example.com' },
            { name: 'to', label: 'To Email(s)', placeholder: 'team@example.com, oncall@example.com', type: 'list', hint: 'Comma separated' },
        ],
    },
    slack: {
        label: 'Slack',
        help: 'In Slack, add an incoming webhook for the channel and paste its address.',
        fields: [
            { name: 'webhook_url', label: 'Webhook URL', placeholder: 'https://hooks.slack.com/services/...', secret: true },
            { name: 'channel', label: 'Channel', placeholder: '#alerts', optional: true },
        ],
    },
    discord: {
        label: 'Discord',
        help: 'In Discord, open the channel’s settings, then Integrations, and create a webhook.',
        fields: [{ name: 'webhook_url', label: 'Webhook URL', placeholder: 'https://discord.com/api/webhooks/...', secret: true }],
    },
    telegram: {
        label: 'Telegram',
        help: 'Create a bot with @BotFather in Telegram, then write to it or add it to your group.',
        fields: [
            { name: 'bot_token', label: 'Bot token', placeholder: '123456789:AA...', secret: true },
            { name: 'chat_id', label: 'Chat ID', placeholder: '-1001234567890', hint: 'A number, or @name for a public channel' },
            { name: 'thread_id', label: 'Topic ID', placeholder: '42', optional: true, hint: 'Only for a group with topics' },
        ],
    },
    teams: {
        label: 'Teams',
        help: 'In Teams, open the channel’s menu, then Workflows, and add the one that posts when a webhook request is received.',
        fields: [{ name: 'webhook_url', label: 'Workflow address', placeholder: 'https://...', secret: true }],
    },
    ntfy: {
        label: 'ntfy',
        help: 'Push messages on your phone, without an account: install the ntfy app and subscribe to a topic with a name nobody can guess.',
        fields: [
            { name: 'topic', label: 'Topic', placeholder: 'uptime-k3v9x2', secret: true },
            { name: 'server', label: 'Server', placeholder: 'https://ntfy.sh', optional: true, hint: 'Leave empty for ntfy.sh' },
            { name: 'token', label: 'Access token', type: 'password', secret: true, optional: true, hint: 'Only for a protected topic' },
        ],
    },
    webhook: {
        label: 'Webhook',
        help: 'Sends every alert as JSON, for anything else.',
        fields: [{ name: 'url', label: 'Target URL', placeholder: 'https://example.com/hook', secret: true }],
    },
};

export const channelTypes = Object.keys(channelKinds) as ChannelType[];

// channelConfig reads a channel's config from the submitted form
export function channelConfig(type: ChannelType, form: { get(name: string): unknown }): Record<string, unknown> {
    const config: Record<string, unknown> = {};
    for (const field of channelKinds[type].fields) {
        const value = String(form.get(field.name) ?? '').trim();
        if (field.type === 'number') config[field.name] = Number(value);
        else if (field.type === 'list') config[field.name] = value.split(',').map((s) => s.trim()).filter(Boolean);
        else config[field.name] = value;
    }
    return config;
}

// channelTarget says in a few words where a channel's alerts go
export function channelTarget(type: ChannelType, config: Record<string, unknown>): string {
    switch (type) {
        case 'email':
            return Array.isArray(config.to) ? config.to.join(', ') : '';
        case 'slack':
            return String(config.channel || 'Webhook');
        case 'telegram':
            return `Chat ${config.chat_id ?? ''}`;
        case 'ntfy':
            return String(config.server || 'https://ntfy.sh');
        case 'webhook':
            return String(config.url ?? '');
        default:
            return 'Webhook';
    }
}
