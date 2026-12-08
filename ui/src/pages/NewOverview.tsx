import { WelcomeBannerIllustration } from '../components/overview/WelcomeBannerIllustration';
import { WelcomeBannerIntro } from '../components/overview/WelcomeBannerIntro';
import { WelcomeBannerTagline } from '../components/overview/WelcomeBannerTagline';
import { WidgetsContainer } from '../components/overview/WidgetsContainer';

export default function NewOverview() {
  return (
    <div className="p-4">
      <section className="flex h-[198px] items-center gap-2.5 rounded-[10px] bg-solitude px-2.5 py-1">
        <WelcomeBannerIntro />
        <div className="flex min-w-0 flex-1 items-center self-stretch">
          <WelcomeBannerIllustration />
          <WelcomeBannerTagline />
        </div>
      </section>
      <WidgetsContainer />
    </div>
  );
}
