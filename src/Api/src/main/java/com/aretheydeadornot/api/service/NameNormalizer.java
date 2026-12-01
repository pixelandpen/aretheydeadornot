package com.aretheydeadornot.api.service;

import java.text.Normalizer;
import java.util.Locale;

public final class NameNormalizer {
    private NameNormalizer() {}

    /**
     * Normalizes a person's name for index-backed case- and accent-insensitive lookups:
     * trims whitespace, collapses internal whitespace, removes diacritics, and lowercases.
     */
    public static String normalize(String input) {
        if (input == null || input.isBlank()) {
            return "";
        }

        String decomposed = Normalizer.normalize(input.trim(), Normalizer.Form.NFD);
        StringBuilder sb = new StringBuilder(decomposed.length());
        boolean prevWasSpace = false;

        for (int i = 0; i < decomposed.length(); ) {
            int cp = decomposed.codePointAt(i);
            i += Character.charCount(cp);

            if (Character.getType(cp) == Character.NON_SPACING_MARK) {
                continue;
            }

            if (Character.isWhitespace(cp)) {
                if (!prevWasSpace) {
                    sb.append(' ');
                    prevWasSpace = true;
                }
            } else {
                sb.append(new String(Character.toChars(cp)).toLowerCase(Locale.ROOT));
                prevWasSpace = false;
            }
        }

        return Normalizer.normalize(sb.toString().trim(), Normalizer.Form.NFC);
    }
}
