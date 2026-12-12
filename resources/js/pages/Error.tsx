interface Props {
    error: {
        status: number;
        message: string;
    };
}

export default function Error({ error }: Props) {
    return (
        <>
            <div className="flex min-h-screen items-center justify-center bg-neutral-950 px-6 text-neutral-100">
                <main className="flex items-center gap-4 text-neutral-400">
                    <span className="border-r border-neutral-100/10 pr-4 text-lg font-medium text-neutral-100">
                        {error.status}
                    </span>
                    <p className="text-sm">{error.message}</p>
                </main>
            </div>
        </>
    );
}
