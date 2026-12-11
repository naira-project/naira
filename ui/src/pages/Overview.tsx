import { WelcomeBannerIllustration } from '../components/overview/WelcomeBannerIllustration';
import { WelcomeBannerIntro } from '../components/overview/WelcomeBannerIntro';
import { WelcomeBannerTagline } from '../components/overview/WelcomeBannerTagline';

export default function NewOverview() {
  return (
    <div className="p-4">
      <section className="flex h-[198px] items-center justify-center gap-2.5 rounded-[10px] bg-solitude py-1 pr-2.5 pl-5">
        <WelcomeBannerIntro />
        <div className="flex min-w-0 flex-1 items-center self-stretch">
          <WelcomeBannerIllustration />
          <WelcomeBannerTagline />
        </div>
      </section>
    </div>
  );
}
