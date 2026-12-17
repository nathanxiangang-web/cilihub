import { useEffect, useState } from "react";
import type { CloudTask } from "../cloudDownloadsApi";
import { IBack, ISearch } from "../icons";
import { action } from "./CloudTaskView";
import MagnetSearch from "./MagnetSearch";

function suggestion(task: CloudTask) {
  const title = (task.files[0]?.name || task.title).replace(/\.mp4$/i, "").trim();
  if (title === "磁力下载" || /magnet:|https?:|urn:btih:/i.test(title)) return "";
  const code = title.match(/(?:^|[^a-z0-9])([a-z]{2,8}[-_]\d{3,7})(?!\d)/i);
  if (code) return code[1];
  const cleaned = title.replace(/\s+/g, " ").replace(/\s+(?:[·|]|4k\b|\d{3,4}p\b).*$/i, "");
  const terms = Array.from(cleaned).length > 40 ? cleaned.split(" ").slice(0, 3).join(" ") : cleaned;
  return Array.from(terms).slice(0, 36).join("");
}

export default function AlternateSources({ task, active, close }: {
  task: CloudTask; active: boolean; close: () => void;
}) {
  const [term, setTerm] = useState(() => suggestion(task));
  const [query, setQuery] = useState(term);
  const [repeat, setRepeat] = useState(0);
  const [running, setRunning] = useState(false);
  useEffect(() => { if (active) document.getElementById("source-search")?.scrollIntoView({ block: "nearest" }); }, [active]);
  return <section id="source-search" aria-label="备用资源">
    <button className={action + " mb-3 bg-s3"} onClick={close}><IBack size={16} />返回任务</button>
    <form className="rounded-(--r-lg) bg-s1 p-4" onSubmit={e => {
      e.preventDefault();
      if (term.trim() === query) setRepeat(n => n + 1);
      else if (term.trim()) { setRepeat(0); setQuery(term.trim()); }
    }}>
      <label htmlFor="source-keyword" className="mb-2 block text-[15px] font-semibold">找备用源</label>
      <div className="flex gap-2">
        <input id="source-keyword" value={term} onChange={e => setTerm(e.target.value)} maxLength={80}
          className="h-11 min-w-0 flex-1 rounded-(--r-ctl) bg-s3 px-3 text-sm text-on focus:outline-2 focus:outline-primary"
          placeholder="输入片名或编号" autoComplete="off" />
        <button type="submit" className={action + " bg-primary text-on-primary"} disabled={running || !term.trim()}>
          <ISearch size={16} />{running ? "查找中" : term.trim() === query ? "重新查找" : "查找"}
        </button>
      </div>
      <p className="mt-3 text-[13px] leading-5 text-mut">已排除原链接。选择其他资源后，原任务仍保留。</p>
    </form>
    {query && <MagnetSearch key={query} query={query} repeat={repeat} active={active} excludeTask={task.id} onRunningChange={setRunning} />}
  </section>;
}
