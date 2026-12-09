import { PluginsContainer } from '../components/overview/PluginsContainer';
import { WelcomeBannerIllustration } from '../components/overview/WelcomeBannerIllustration';
import { WelcomeBannerIntro } from '../components/overview/WelcomeBannerIntro';
import { WelcomeBannerTagline } from '../components/overview/WelcomeBannerTagline';
import { WidgetsContainer } from '../components/overview/WidgetsContainer';

export default function NewOverview() {
  return (
    <div className="flex min-h-screen flex-[1_0_0] flex-col items-center justify-center gap-2.5 self-stretch p-2.5">
      <section className="flex h-[198px] items-center gap-2.5 self-stretch rounded-[10px] bg-solitude px-2.5 py-1">
        <WelcomeBannerIntro />
        <div className="flex min-w-0 flex-1 items-center self-stretch">
          <WelcomeBannerIllustration />
          <WelcomeBannerTagline />
        </div>
      </section>
      <div className="flex grow flex-col items-start gap-2.5 self-stretch">
        <WidgetsContainer />
        <div className="flex grow items-start justify-center gap-2.5 self-stretch">
          <section aria-label="Recently added" className="min-w-0 flex-[1_0_0] self-stretch" />
          <PluginsContainer />
        </div>
      </div>
    </div>
  );
}
