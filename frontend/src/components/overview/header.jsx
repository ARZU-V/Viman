import { NewProject } from "../common/NewProject"

export function OverViewHeader(){
    return(
        <div className="sticky top-0 z-50 w-full bg-[#0b0b0b] border-b border-neutral-800 px-6 h-16 flex items-center justify-between text-neutral-200 font-mono">
            <div>Ballls</div>
            <NewProject></NewProject>
            <div>
                diihhh
            </div>
        </div>
    )
}