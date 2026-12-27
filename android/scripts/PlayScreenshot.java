import java.awt.Graphics2D;
import java.awt.image.BufferedImage;
import java.io.File;
import java.io.IOException;
import javax.imageio.ImageIO;

/**
 * Makes a phone screenshot as Google Play takes it (docs/release/screenshots.md), for scripts/screenshots.sh,
 * and checks the versioned ones, for scripts/check-release-docs.sh:
 *
 *   java scripts/PlayScreenshot.java <in.png> <out.png>
 *   java scripts/PlayScreenshot.java --check <png>…
 *
 * The emulator's `screencap` writes a PNG with an alpha channel; Play wants a JPEG or a 24-bit PNG without
 * one. The first form writes the same pixels as 24-bit RGB, after checking Play's sizes: each side between
 * 320 and 3840 px, the long side at most twice the short one, and 9:16 (the portrait ratio Play recommends,
 * with a short side of at least 1080 px so that the listing can feature them). `--check` checks the same of
 * each image, and that it has no alpha. Both exit with 1 when an image breaks any of them.
 */
public class PlayScreenshot {
    static final int MIN_SIDE = 320;
    static final int MAX_SIDE = 3840;
    static final int FEATURED_MIN_SIDE = 1080;

    public static void main(String[] args) throws IOException {
        if (args.length >= 1 && args[0].equals("--check")) {
            int failures = 0;
            for (int i = 1; i < args.length; i++) {
                BufferedImage image = ImageIO.read(new File(args[i]));
                String problem = image == null ? "not an image" : problem(image);
                if (problem == null && image.getColorModel().hasAlpha()) problem = "has an alpha channel";
                if (problem != null) {
                    System.err.println("PlayScreenshot: " + args[i] + ": " + problem);
                    failures++;
                }
            }
            System.exit(failures == 0 ? 0 : 1);
        }
        if (args.length != 2) {
            System.err.println("usage: java PlayScreenshot.java <in.png> <out.png> | --check <png>...");
            System.exit(2);
        }
        BufferedImage in = ImageIO.read(new File(args[0]));
        if (in == null) fail(args[0] + ": not an image");
        String problem = problem(in);
        if (problem != null) fail(args[0] + ": " + problem);

        BufferedImage out = new BufferedImage(in.getWidth(), in.getHeight(), BufferedImage.TYPE_INT_RGB);
        Graphics2D g = out.createGraphics();
        g.drawImage(in, 0, 0, null);
        g.dispose();
        if (!ImageIO.write(out, "png", new File(args[1]))) fail(args[1] + ": no PNG writer");
    }

    /** What makes [image] unfit for Play's phone screenshots, or null. */
    static String problem(BufferedImage image) {
        int width = image.getWidth();
        int height = image.getHeight();
        int shortSide = Math.min(width, height);
        int longSide = Math.max(width, height);
        String size = width + "x" + height;
        if (shortSide < MIN_SIDE || longSide > MAX_SIDE) return size + " has a side outside 320-3840 px";
        if (longSide > 2 * shortSide) return size + " is longer than twice its width";
        if (width * 16 != height * 9) return size + " is not 9:16 portrait";
        if (shortSide < FEATURED_MIN_SIDE) return size + " is narrower than 1080 px";
        return null;
    }

    static void fail(String message) {
        System.err.println("PlayScreenshot: " + message);
        System.exit(1);
    }
}
