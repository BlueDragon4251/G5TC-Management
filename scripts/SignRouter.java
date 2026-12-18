import java.nio.file.*;
import java.security.*;
import java.util.*;
import java.nio.charset.StandardCharsets;

// Runs only inside the protected release job. No network and no key export.
class SignRouter {
    public static void main(String[] args) throws Exception {
        var password = System.getenv("G5TC_SIGNING_PASSWORD").toCharArray();
        KeyStore store = KeyStore.getInstance("PKCS12");
        try (var input = Files.newInputStream(Path.of(args[0]))) { store.load(input, password); }
        var alias = "g5tc-release";
        var pub = store.getCertificate(alias).getPublicKey();
        var pem = Files.readString(Path.of("router/ota-key.pem")).replaceAll("-----[^-]+-----","").replaceAll("\\s","");
        if (!MessageDigest.isEqual(pub.getEncoded(),Base64.getDecoder().decode(pem))) throw new SecurityException("Wrong release identity");
        byte[] manifest = Files.readAllBytes(Path.of(args[1]));
        if (manifest.length>4096) throw new SecurityException("Manifest size");
        var sig = Signature.getInstance("SHA256withRSA");
        sig.initSign((PrivateKey)store.getKey(alias,password));
        Arrays.fill(password,'\0');
        sig.update("G5TC-HOME-OTA-V1\n".getBytes(StandardCharsets.US_ASCII));
        sig.update(manifest);
        var b64 = Base64.getEncoder();
        String out = "{\"Payload\":\""+b64.encodeToString(manifest)+"\",\"Signature\":\""+b64.encodeToString(sig.sign())+"\"}";
        Files.writeString(Path.of(args[2]),out);
    }
}
