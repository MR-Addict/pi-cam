export interface StatItem {
  label: string;
  value: string;
  mono?: boolean;
}

export default function StatCard({ title, items }: { title: string; items: StatItem[] }) {
  return (
    <section className="card stat-card">
      <h2>{title}</h2>
      <dl>
        {items.map((item) => (
          <div className="stat-row" key={item.label}>
            <dt>{item.label}</dt>
            <dd className={item.mono ? 'is-mono' : undefined} title={item.value}>
              {item.value}
            </dd>
          </div>
        ))}
      </dl>
    </section>
  );
}
