import { WelcomeBannerIllustration } from '../components/overview/WelcomeBannerIllustration';
import { WelcomeBannerIntro } from '../components/overview/WelcomeBannerIntro';
import { WelcomeBannerTagline } from '../components/overview/WelcomeBannerTagline';
import { WidgetsContainer } from '../components/overview/WidgetsContainer';

export default function NewOverview() {
  return (
    <div className="flex flex-col gap-4 p-4">
      <section className="flex items-center gap-5 self-stretch rounded-[10px] bg-solitude">
        <WelcomeBannerIntro />
        <WelcomeBannerIllustration />
        <WelcomeBannerTagline />
      </section>
      <WidgetsContainer />
    </div>
  );
}
