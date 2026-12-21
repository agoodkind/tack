import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.util.stream.Stream;

// SeedDJLCache populates and verifies native PyTorch and HuggingFace
// tokenizers libraries in the target DJL cache directory at image build time.
public final class SeedDJLCache {
    public static void main(String[] args) throws Exception {
        if (args.length != 1) {
            throw new IllegalArgumentException("usage: SeedDJLCache <cache-dir>");
        }

        Path cacheDir = Paths.get(args[0]).toAbsolutePath();
        Files.createDirectories(cacheDir);
        System.setProperty("DJL_CACHE_DIR", cacheDir.toString());
        System.setProperty("ENGINE_CACHE_DIR", cacheDir.toString());
        System.setProperty("PYTORCH_PRECXX11", "true");

        ai.djl.pytorch.jni.LibUtils.loadLibrary();
        ai.djl.huggingface.tokenizers.jni.LibUtils.checkStatus();

        for (String subdir : new String[]{"pytorch", "tokenizers"}) {
            Path path = cacheDir.resolve(subdir);
            if (!Files.isDirectory(path)) {
                throw new IllegalStateException("missing DJL cache directory: " + path);
            }
            try (Stream<Path> entries = Files.list(path)) {
                if (entries.findAny().isEmpty()) {
                    throw new IllegalStateException("empty DJL cache directory: " + path);
                }
            }
        }
    }
}
