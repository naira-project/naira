import { WelcomeBannerIllustration } from '../components/overview/WelcomeBannerIllustration';
import { WelcomeBannerIntro } from '../components/overview/WelcomeBannerIntro';
import { WelcomeBannerTagline } from '../components/overview/WelcomeBannerTagline';

export default function NewOverview() {
  return (
    <section className="flex min-h-[198px] items-center justify-center gap-2.5 self-stretch rounded-[10px] bg-solitude py-1 pr-2.5 pl-10">
      <WelcomeBannerIntro />
      <div className="flex min-w-0 flex-1 items-center self-stretch 2xl:w-[566px] 2xl:flex-none">
        <WelcomeBannerIllustration />
        <WelcomeBannerTagline />
      </div>
    </section>
  );
}
