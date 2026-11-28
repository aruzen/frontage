#include "frontage-client.h"
#include <cassert>
#include <iostream>
#include <string>

static std::string read_response(char* raw)
{
    assert(raw != nullptr);
    std::string response(raw);
    FreeSampleGameString(raw);
    return response;
}

int main()
{
    assert(SampleGameAPIVersion() == 1);
    const auto game = CreateSampleGame(1);
    assert(game != 0);
    const auto initial = read_response(GetSampleGameState(game));
    assert(initial.find("\"ok\":true") != std::string::npos);
    assert(initial.find("\"catalogue\":[") != std::string::npos);
    for (const char* key : {"scout", "cleric", "sage", "poison", "barrier", "weaken",
                            "chain_lightning", "recall", "sacrifice", "blizzard", "renewal", "recharge", "architect"}) {
        assert(initial.find("\"key\":\"" + std::string(key) + "\"") != std::string::npos);
    }
    assert(initial.find("\"poison_turns\":0") != std::string::npos);
    assert(initial.find("\"shield\":0") != std::string::npos);
    for (const char* text : {"play 6 B4", "play 4 B4", "skill B4 build"}) {
        std::string input(text);
        const auto response = read_response(ApplySampleGameCommand(game, input.data()));
        assert(response.find("\"ok\":true") != std::string::npos);
    }
    const auto built = read_response(GetSampleGameState(game));
    assert(built.find("\"structures\":[{") != std::string::npos);
    assert(built.find("\"structures_built\":1") != std::string::npos);
    assert(built.find("\"deaths\":0") != std::string::npos);
    char command[] = "auto";
    const auto result = read_response(ApplySampleGameCommand(game, command));
    assert(result.find("\"ok\":true") != std::string::npos);
    assert(result.find("\"over\":true") != std::string::npos);
    assert(CloseSampleGame(game) == 0);
    std::cout << "MSVC sample-game C API smoke check passed (25 card types, construction and autoplay).\n";
}
