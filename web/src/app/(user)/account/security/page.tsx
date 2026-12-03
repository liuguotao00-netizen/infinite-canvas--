import { SecurityView } from "./security-view";

export default function AccountSecurityPage() {
    return (
        <div className="h-full overflow-y-auto">
            <div className="mx-auto w-full max-w-3xl px-4 py-8">
                <SecurityView />
            </div>
        </div>
    );
}