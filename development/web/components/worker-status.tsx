import type { CSSProperties } from "react";

export type WorkerPresentation = {
    status: string;
    reason: string;
    reasons?: string[];
    connected: boolean;
    accepting: boolean;
    active?: number;
};

const styles: Record<
    string,
    { color: string; background: string }
> = {
    Online: {
        color: "#166534",
        background: "#dcfce7",
    },
    Computing: {
        color: "#4338ca",
        background: "#e0e7ff",
    },
    Gaming: {
        color: "#7e22ce",
        background: "#f3e8ff",
    },
    Paused: {
        color: "#475569",
        background: "#f1f5f9",
    },
    Protected: {
        color: "#92400e",
        background: "#fef3c7",
    },
    Updating: {
        color: "#0369a1",
        background: "#e0f2fe",
    },
    Thermal: {
        color: "#b91c1c",
        background: "#fee2e2",
    },
    Offline: {
        color: "#64748b",
        background: "#f1f5f9",
    },
    Maintenance: {
        color: "#0369a1",
        background: "#e0f2fe",
    },
    Stopping: {
        color: "#92400e",
        background: "#fef3c7",
    },
    Unavailable: {
        color: "#475569",
        background: "#f1f5f9",
    },
};

const badgeStyle: CSSProperties = {
    display: "inline-flex",
    alignItems: "center",
    gap: 6,
    padding: "4px 9px",
    borderRadius: 6,
    fontSize: 12,
    fontWeight: 600,
};

export function WorkerStatus({
    presentation,
}: {
    presentation: WorkerPresentation;
}) {
    const status =
        Object.prototype.hasOwnProperty.call(
            styles,
            presentation.status,
        )
            ? presentation.status
            : "Unavailable";

    const palette = styles[status];

    return (
        <div
            style={{
                display: "grid",
                gap: 4,
                justifyItems: "start",
            }}
        >
            <span
                style={{
                    ...badgeStyle,
                    ...palette,
                }}
            >
                <span
                    aria-hidden="true"
                    style={{
                        width: 7,
                        height: 7,
                        background: palette.color,
                        borderRadius: "50%",
                    }}
                />

                {status}
            </span>

            <small
                style={{
                    fontSize: 11,
                    color: "#64748b",
                }}
            >
                {presentation.reason}
            </small>

            {typeof presentation.active === "number" &&
                presentation.active > 0 && (
                    <small>
                        {presentation.active} active
                    </small>
                )}
        </div>
    );
}
