const LINES = ['More models.', 'More data.', 'More possibilities.'];

export function WelcomeBannerTagline() {
  return (
    <div className="ml-[6.58%] flex min-w-0 flex-1 flex-col items-start justify-center gap-2.5 self-stretch py-[34px]">
      {LINES.map((line) => (
        <p key={line} className="text-xl font-medium text-deep-sapphire">
          {line}
        </p>
      ))}
    </div>
  );
}
