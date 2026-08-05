interface Props {
  title: string;
}

const MagicBadge = ({ title }: Props) => {
  return (
    <div className="inline-flex items-center gap-2 rounded-full border border-zinc-800 bg-zinc-900/80 px-3.5 py-1 text-xs font-mono text-zinc-300 backdrop-blur-md shadow-xs">
      <span className="w-1.5 h-1.5 rounded-full bg-zinc-400" />
      <span>{title}</span>
    </div>
  );
};

export default MagicBadge;
